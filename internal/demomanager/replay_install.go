package demomanager

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// ReplayFile is a content manifest entry. Nothing outside this manifest can
// be removed by UninstallReplay.
type ReplayFile struct {
	Relative string `json:"relative"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

type ReplayInstall struct {
	Mode        parser.PlaybackMode `json:"mode"`
	Map         string              `json:"map"`
	Demo        string              `json:"demo"`
	Source      string              `json:"source"`
	Destination string              `json:"destination"`
	GameRoot    string              `json:"game_root"`
	Files       []ReplayFile        `json:"files"`
	InstalledAt string              `json:"installed_at"`
}

type ReplaySource struct {
	Mode        parser.PlaybackMode `json:"mode"`
	Map         string              `json:"map"`
	Demo        string              `json:"demo"`
	Path        string              `json:"path"`
	Destination string              `json:"destination"`
}

func replayModes(mode parser.PlaybackMode) ([]parser.PlaybackMode, error) {
	switch mode {
	case parser.ModePreGame, parser.ModeFull:
		return []parser.PlaybackMode{mode}, nil
	case parser.ModeAll:
		return []parser.PlaybackMode{parser.ModePreGame, parser.ModeFull}, nil
	default:
		return nil, fmt.Errorf("invalid Bot Replay deployment mode: %s", mode)
	}
}

// ReplayDataRoot returns the SourceMod botmimic data root that bot_replay.sp
// searches through BuildPath(Path_SM). Never confuse this with raw .dem.
func ReplayDataRoot(gameDir string) (string, error) {
	game, err := ResolveGameDir(gameDir)
	if err != nil {
		return "", err
	}
	sm := filepath.Join(game, "addons", "sourcemod")
	if _, err := os.Stat(filepath.Join(sm, "plugins", "bot_replay.smx")); err != nil {
		return "", fmt.Errorf("no installed bot_replay.smx under %s: %w", sm, err)
	}
	data := filepath.Join(sm, "data", "botmimic")
	info, err := os.Stat(data)
	if err != nil {
		return "", fmt.Errorf("SourceMod botmimic data directory missing: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", data)
	}
	return resolveExistingDir(data)
}

// ReplaySources lists only files actually generated and validated by the
// encoder for this selected demo, never raw files from the game folder.
func (c *Config) ReplaySources(demoPath string, mode parser.PlaybackMode) ([]ReplaySource, error) {
	requested, err := replayModes(mode)
	if err != nil {
		return nil, err
	}
	mapName, demoName, err := parser.ReplayOutputIdentity(demoPath)
	if err != nil {
		return nil, err
	}
	outputRoot, err := resolveExistingDir(c.OutputDir)
	if err != nil {
		return nil, fmt.Errorf("output directory: %w", err)
	}
	var gameData string
	if c.GameDir != "" {
		gameData, err = ReplayDataRoot(c.GameDir)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, errors.New("set the CS:GO Legacy game directory first")
	}
	result := make([]ReplaySource, 0, len(requested))
	for _, m := range requested {
		source := filepath.Join(outputRoot, string(m), mapName, demoName)
		dest := filepath.Join(gameData, string(m), mapName, demoName)
		if _, err := os.Stat(source); err != nil {
			return nil, fmt.Errorf("%s output is missing for %s: %w; run analysis for this mode first", m, demoName, err)
		}
		srcReal, err := resolveExistingDir(source)
		if err != nil {
			return nil, fmt.Errorf("invalid %s output: %w", m, err)
		}
		if !isInside(outputRoot, srcReal) {
			return nil, fmt.Errorf("replay output escaped the configured output directory")
		}
		if err := parser.ValidateReplayModeDir(srcReal, m); err != nil {
			return nil, fmt.Errorf("invalid %s replay output: %w", m, err)
		}
		result = append(result, ReplaySource{Mode: m, Map: mapName, Demo: demoName, Path: srcReal, Destination: dest})
	}
	return result, nil
}

func regularReplayFiles(root string) ([]ReplayFile, error) {
	var files []ReplayFile
	total := int64(0)
	recCount := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in replay output: %s", path)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("nonregular replay file: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if len(files) >= 5000 {
			return errors.New("replay output exceeds 5000 files")
		}
		digest, bytes, err := hashFile(path)
		if err != nil {
			return err
		}
		if bytes > (1 << 30) {
			return fmt.Errorf("replay file too large: %s", rel)
		}
		total += bytes
		if total > (4 << 30) {
			return fmt.Errorf("replay output exceeds 4 GB")
		}
		if strings.EqualFold(filepath.Ext(rel), ".rec") {
			// Current and legacy recordings can use t/ct in place of T/CT.
			// Keep the required roundN/team/file.rec structure strict.
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) != 3 || !validReplayRoundDir(parts[0]) {
				return fmt.Errorf("REC must be under roundN/T or roundN/CT: %s", rel)
			}
			if !strings.EqualFold(parts[1], "T") && !strings.EqualFold(parts[1], "CT") {
				return fmt.Errorf("REC team directory must be T or CT (case-insensitive): %s", rel)
			}
			if err := checkRecHeader(path); err != nil {
				return fmt.Errorf("invalid %s: %w", rel, err)
			}
			recCount++
		}
		files = append(files, ReplayFile{Relative: filepath.ToSlash(rel), SHA256: digest, Size: bytes})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if recCount == 0 {
		return nil, fmt.Errorf("replay output has no playable .rec files")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Relative < files[j].Relative })
	return files, nil
}

func validReplayRoundDir(name string) bool {
	if len(name) < len("round1") || !strings.EqualFold(name[:5], "round") || name[5] == '0' {
		return false
	}
	for _, ch := range name[5:] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func checkRecHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [5]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return err
	}
	if binary.LittleEndian.Uint32(header[:4]) != 0xdeadbeef || header[4] != 2 {
		return errors.New("unsupported BotMimic REC magic or version")
	}
	return nil
}

func copyReplayFiles(source, staging string, files []ReplayFile) error {
	for _, f := range files {
		sourceFile := filepath.Join(source, filepath.FromSlash(f.Relative))
		target := filepath.Join(staging, filepath.FromSlash(f.Relative))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		src, err := os.Open(sourceFile)
		if err != nil {
			return err
		}
		srcInfo, err := src.Stat()
		if err != nil {
			src.Close()
			return err
		}
		dst, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			src.Close()
			return err
		}
		h := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(dst, h), src)
		if err := dst.Sync(); copyErr == nil {
			copyErr = err
		}
		if err := dst.Close(); copyErr == nil {
			copyErr = err
		}
		src.Close()
		if copyErr != nil {
			return copyErr
		}
		if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
			return fmt.Errorf("source file changed during deployment: %s", f.Relative)
		}
		// A protected source REC must stay protected in the game installation.
		// The staging file remains writable until its copy and hash complete.
		if strings.EqualFold(filepath.Ext(f.Relative), ".rec") && srcInfo.Mode().Perm()&0222 == 0 {
			if err := os.Chmod(target, 0444); err != nil {
				return fmt.Errorf("preserve REC read-only attribute %s: %w", f.Relative, err)
			}
		}
	}
	return nil
}

func (c *Config) installedReplayByPath(destination string) (ReplayInstall, bool) {
	r, ok := c.ReplayInstalls[pathKey(destination)]
	return r, ok
}

// InstallReplay atomically publishes each mode only after validating and
// copying all requested modes. It refuses to overwrite any preset, including
// an older untracked installation.
func (c *Config) InstallReplay(demoPath string, mode parser.PlaybackMode, configPath string) ([]ReplayInstall, error) {
	sources, err := c.ReplaySources(demoPath, mode)
	if err != nil {
		return nil, err
	}
	data, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return nil, err
	}
	staged := make([]string, len(sources))
	records := make([]ReplayInstall, len(sources))
	for i, s := range sources {
		if _, err := os.Lstat(s.Destination); err == nil {
			return nil, fmt.Errorf("%s replay is already installed or conflicts with an existing preset; never overwrite: %s", s.Mode, s.Destination)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if _, ok := c.installedReplayByPath(s.Destination); ok {
			// The destination folder no longer exists on disk (already removed
			// externally). Clear the stale registry entry so re-installation is
			// never deadlocked.
			delete(c.ReplayInstalls, pathKey(s.Destination))
		}
		files, err := regularReplayFiles(s.Path)
		if err != nil {
			return nil, fmt.Errorf("%s output: %w", s.Mode, err)
		}
		records[i] = ReplayInstall{
			Mode: s.Mode, Map: s.Map, Demo: s.Demo, Source: s.Path, Destination: s.Destination,
			GameRoot: c.GameDir, Files: files, InstalledAt: time.Now().Format(time.RFC3339),
		}
	}
	defer func() {
		for _, stage := range staged {
			if stage != "" {
				_ = removeOwnedReplayTree(stage)
			}
		}
	}()
	// Stage outside <mode>/<map>: bot_replay must never select an incomplete
	// deployment as a random demo folder during a running match.
	for i, s := range sources {
		staged[i], err = os.MkdirTemp(data, ".replay-install-*")
		if err != nil {
			return nil, err
		}
		if err = copyReplayFiles(s.Path, staged[i], records[i].Files); err != nil {
			return nil, fmt.Errorf("stage %s replay: %w", s.Mode, err)
		}
	}
	var published []string
	rollback := func() {
		for _, path := range published {
			_ = removeOwnedReplayTree(path)
		}
	}
	for i, s := range sources {
		if err = os.MkdirAll(filepath.Dir(s.Destination), 0755); err != nil {
			rollback()
			return nil, err
		}
		if _, err = os.Lstat(s.Destination); err == nil {
			rollback()
			return nil, fmt.Errorf("destination appeared during installation: %s", s.Destination)
		} else if !errors.Is(err, os.ErrNotExist) {
			rollback()
			return nil, err
		}
		if err = os.Rename(staged[i], s.Destination); err != nil {
			rollback()
			return nil, err
		}
		staged[i] = ""
		published = append(published, s.Destination)
	}
	for _, rec := range records {
		c.ReplayInstalls[pathKey(rec.Destination)] = rec
	}
	if err := c.Save(configPath); err != nil {
		for _, rec := range records {
			delete(c.ReplayInstalls, pathKey(rec.Destination))
		}
		rollback()
		return nil, fmt.Errorf("installation registry save failed: %w", err)
	}
	return records, nil
}

func (c *Config) ManagedReplays() []ReplayInstall {
	var out []ReplayInstall
	for _, rec := range c.ReplayInstalls {
		if pathKey(rec.GameRoot) == pathKey(c.GameDir) {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Map == out[j].Map {
			if out[i].Demo == out[j].Demo {
				return out[i].Mode < out[j].Mode
			}
			return out[i].Demo < out[j].Demo
		}
		return out[i].Map < out[j].Map
	})
	if out == nil {
		return []ReplayInstall{}
	}
	return out
}

func (c *Config) ValidateManagedReplay(rec ReplayInstall) error {
	if rec.Destination == "" || rec.GameRoot == "" || pathKey(rec.GameRoot) != pathKey(c.GameDir) {
		return errors.New("record belongs to a different game directory")
	}
	root, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return err
	}
	expected := filepath.Join(root, string(rec.Mode), rec.Map, rec.Demo)
	if pathKey(expected) != pathKey(rec.Destination) || !isInside(root, expected) {
		return errors.New("record destination is not the expected botmimic directory")
	}
	info, err := os.Lstat(expected)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("installed replay directory was replaced")
	}
	actual, err := scanInstalledReplay(expected)
	if err != nil {
		return err
	}
	if len(actual) != len(rec.Files) {
		return fmt.Errorf("installed replay has extra or missing files; refusing deletion")
	}
	for i := range actual {
		if actual[i].Relative != rec.Files[i].Relative ||
			actual[i].SHA256 != rec.Files[i].SHA256 ||
			actual[i].Size != rec.Files[i].Size {
			return fmt.Errorf("installed replay was modified (%s); refusing deletion", actual[i].Relative)
		}
	}
	return nil
}

func scanInstalledReplay(root string) ([]ReplayFile, error) {
	var files []ReplayFile
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in installed replay: %s", path)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected nonregular file: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		hash, size, err := hashFile(path)
		if err != nil {
			return err
		}
		files = append(files, ReplayFile{Relative: filepath.ToSlash(rel), SHA256: hash, Size: size})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Relative < files[j].Relative })
	return files, nil
}

// renameReplayWithRetry tolerates brief Windows sharing locks (e.g. a
// scanning process closing a directory handle). A persistent game/plugin
// handle must be released by its owner: never force-remove or mutate REC.
func renameReplayWithRetry(source, target string) error {
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		err = os.Rename(source, target)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || (!errors.Is(err, syscall.Errno(5)) && !errors.Is(err, syscall.Errno(32))) {
			return err
		}
		if attempt < 5 {
			time.Sleep(200 * time.Millisecond)
		}
	}
	return err
}

// UninstallReplay removes only an unchanged directory owned by this manager.
// A rename-to-trash keeps the visible demo unavailable while registry updates.
func (c *Config) UninstallReplay(destination, configPath string) error {
	key := pathKey(destination)
	rec, ok := c.ReplayInstalls[key]
	if !ok {
		return errors.New("this Bot Replay installation was not created by this manager")
	}
	if _, statErr := os.Lstat(rec.Destination); errors.Is(statErr, os.ErrNotExist) {
		delete(c.ReplayInstalls, key)
		if err := c.Save(configPath); err != nil {
			c.ReplayInstalls[key] = rec
			return fmt.Errorf("failed to clear stale replay record: %w", err)
		}
		return nil
	}
	if err := c.ValidateManagedReplay(rec); err != nil {
		return err
	}
	data, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return err
	}
	trash, err := os.MkdirTemp(data, ".replay-uninstall-*")
	if err != nil {
		return err
	}
	if err := os.Remove(trash); err != nil {
		return err
	}
	if err := renameReplayWithRetry(rec.Destination, trash); err != nil {
		return fmt.Errorf("无法卸载回放：目录重命名失败，原回放保持不变：%w。请退出 CS:GO 和服务器，关闭占用 REC 的程序后重试；不会强制删除", err)
	}
	delete(c.ReplayInstalls, key)
	if err := c.Save(configPath); err != nil {
		c.ReplayInstalls[key] = rec
		if restoreErr := os.Rename(trash, rec.Destination); restoreErr != nil {
			return fmt.Errorf("settings save failed: %w; restore %s from %s: %v", err, rec.Destination, trash, restoreErr)
		}
		return fmt.Errorf("settings save failed, removal rolled back: %w", err)
	}
	if err := removeOwnedReplayTree(trash); err != nil {
		return fmt.Errorf("removed from Bot Replay but could not clear temporary folder %s: %w", trash, err)
	}
	return nil
}
