package demomanager

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func checkedSource(root, name string) (string, error) {
	if !strings.EqualFold(filepath.Ext(name), ".dem") {
		return "", errors.New("only .dem files are supported")
	}
	rootReal, err := resolveExistingDir(root)
	if err != nil {
		return "", err
	}
	abs, err := canonical(name)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	if !isInside(rootReal, real) {
		return "", fmt.Errorf("demo is outside the configured directory: %s", real)
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("source demo must not be a symlink")
	}
	info, err = os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("source demo must be a regular file")
	}
	return real, nil
}

func hashFile(name string) (string, int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// copyExclusive only creates a new destination. Existing demos are never
// replaced, even when the library file has the same name.
func copyExclusive(source, target string) (hash string, size int64, err error) {
	if _, err := os.Lstat(target); err == nil {
		return "", 0, fmt.Errorf("destination already exists (no overwrite): %s", target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", 0, err
	}
	f, err := os.Open(source)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	temp, err := os.CreateTemp(filepath.Dir(target), ".minidemo-copy-*.tmp")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(temp.Name())
	hasher := sha256.New()
	size, err = io.Copy(io.MultiWriter(temp, hasher), f)
	if err != nil {
		temp.Close()
		return "", 0, err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return "", 0, err
	}
	if err = temp.Close(); err != nil {
		return "", 0, err
	}
	if err = os.Chmod(temp.Name(), 0644); err != nil {
		return "", 0, err
	}
	if _, err = os.Lstat(target); err == nil {
		return "", 0, fmt.Errorf("destination appeared while copying: %s", target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", 0, err
	}
	if err = os.Rename(temp.Name(), target); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), size, nil
}

func (c *Config) InstallDemo(source, configPath string) (string, error) {
	if c.GameDir == "" || c.LibraryDir == "" {
		return "", errors.New("configure both game and demo library directories first")
	}
	game, err := resolveExistingDir(c.GameDir)
	if err != nil {
		return "", err
	}
	source, err = checkedSource(c.LibraryDir, source)
	if err != nil {
		return "", err
	}
	target := filepath.Join(game, filepath.Base(source))
	if pathKey(source) == pathKey(target) {
		return "", errors.New("source and destination are the same")
	}
	hash, size, err := copyExclusive(source, target)
	if err != nil {
		return "", err
	}
	c.copyVoiceCache(source, target)
	c.Installs[pathKey(target)] = InstalledDemo{
		Source: source, Destination: target, GameRoot: game,
		SHA256: hash, Size: size, InstalledAt: time.Now().Format(time.RFC3339),
	}
	if err := c.Save(configPath); err != nil {
		delete(c.Installs, pathKey(target))
		delete(c.VoiceScans, pathKey(target))
		if removeErr := os.Remove(target); removeErr != nil {
			return "", fmt.Errorf("settings save failed: %w; rollback failed: %v", err, removeErr)
		}
		return "", fmt.Errorf("settings save failed (copied file rolled back): %w", err)
	}
	return target, nil
}

func (c *Config) ManagedInstalls() []InstalledDemo {
	var records []InstalledDemo
	for _, entry := range c.Installs {
		if c.GameDir != "" && pathKey(entry.GameRoot) == pathKey(c.GameDir) {
			records = append(records, entry)
		}
	}
	sortInstalls(records)
	return records
}

func sortInstalls(records []InstalledDemo) {
	// Insertion sort: install lists are typically tiny, and this keeps the
	// output stable even when a JSON map has nondeterministic iteration order.
	for i := 1; i < len(records); i++ {
		for j := i; j > 0 && strings.ToLower(records[j].Destination) < strings.ToLower(records[j-1].Destination); j-- {
			records[j], records[j-1] = records[j-1], records[j]
		}
	}
}

// UninstallDemo only removes a byte-for-byte unchanged file previously
// installed by this tool into the CURRENT selected game directory.
// It cannot remove original Steam demos, user's own recordings, or files
// that have been replaced/edited since installation.
func (c *Config) UninstallDemo(destination, configPath string) error {
	entry, tracked := c.Installs[pathKey(destination)]
	if !tracked {
		return errors.New("this demo was not installed by this manager; refusing to remove it")
	}
	if c.GameDir == "" || pathKey(entry.GameRoot) != pathKey(c.GameDir) {
		return errors.New("the managed demo belongs to another game directory")
	}
	game, err := resolveExistingDir(c.GameDir)
	if err != nil {
		return err
	}
	dest, err := canonical(entry.Destination)
	if err != nil {
		return err
	}
	if pathKey(filepath.Dir(dest)) != pathKey(game) || !strings.EqualFold(filepath.Ext(dest), ".dem") {
		return errors.New("managed destination is not a direct .dem child of the game directory")
	}
	info, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("managed destination is not a regular file")
	}
	digest, size, err := hashFile(dest)
	if err != nil {
		return err
	}
	if size != entry.Size || !strings.EqualFold(digest, entry.SHA256) {
		return errors.New("game demo has been modified since installation; refusing to remove it")
	}
	f, err := os.CreateTemp(game, ".minidemo-uninstall-*.tmp")
	if err != nil {
		return err
	}
	tempPath := f.Name()
	f.Close()
	os.Remove(tempPath)
	if err := os.Rename(dest, tempPath); err != nil {
		return err
	}
	key := pathKey(destination)
	delete(c.Installs, key)
	oldCache, hadCache := c.VoiceScans[key]
	delete(c.VoiceScans, key)
	if err := c.Save(configPath); err != nil {
		c.Installs[key] = entry
		if hadCache {
			c.VoiceScans[key] = oldCache
		}
		if restoreErr := os.Rename(tempPath, dest); restoreErr != nil {
			return fmt.Errorf("settings save failed: %w; restore %s from %s manually: %v", err, dest, tempPath, restoreErr)
		}
		return fmt.Errorf("settings save failed; deletion rolled back: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		return fmt.Errorf("managed demo hidden as %s but could not delete backup: %w", tempPath, err)
	}
	return nil
}

// Import a game demo to the library for analysis and archival. Never delete
// the original game file and never overwrite an existing library copy.
func (c *Config) ImportGameDemo(source string) (string, error) {
	if c.GameDir == "" || c.LibraryDir == "" {
		return "", errors.New("configure both game and demo library directories first")
	}
	source, err := checkedSource(c.GameDir, source)
	if err != nil {
		return "", err
	}
	library, err := resolveExistingDir(c.LibraryDir)
	if err != nil {
		return "", err
	}
	destination := filepath.Join(library, filepath.Base(source))
	if _, _, err := copyExclusive(source, destination); err != nil {
		return "", err
	}
	c.copyVoiceCache(source, destination)
	return destination, nil
}
