package demomanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

type VoiceScan struct {
	Size        int64  `json:"size"`
	ModifiedNS  int64  `json:"modified_ns"`
	Packets     int    `json:"packets"`
	EncodedSize int    `json:"encoded_size"`
	Map         string `json:"map,omitempty"`
	Error       string `json:"error,omitempty"`
	ScannedAt   string `json:"scanned_at"`
}

type InstalledDemo struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	GameRoot    string `json:"game_root"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	InstalledAt string `json:"installed_at"`
}

type Config struct {
	GameDir        string                   `json:"game_dir"`
	LibraryDir     string                   `json:"library_dir"`
	OutputDir      string                   `json:"output_dir"`
	ReplayMode     parser.PlaybackMode      `json:"replay_mode"`
	VoiceMode      parser.VoiceMode         `json:"voice_mode"`
	VoiceExtractor string                   `json:"voice_extractor,omitempty"`
	VoiceScans     map[string]VoiceScan     `json:"voice_scans"`
	Installs       map[string]InstalledDemo `json:"managed_installs"`
	ReplayInstalls map[string]ReplayInstall `json:"bot_replay_installs"`
}

// Keep user-specific paths out of Git and the public project directory.
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "MiniDemoEncoder", "demo-manager.json"), nil
}

func DefaultConfig(projectDir string) *Config {
	if resolved, err := resolveCanonicalPath(projectDir); err == nil {
		projectDir = resolved
	}
	return &Config{
		OutputDir:      filepath.Join(projectDir, "output"),
		ReplayMode:     parser.ModeAll,
		VoiceMode:      parser.VoiceIndex,
		VoiceScans:     map[string]VoiceScan{},
		Installs:       map[string]InstalledDemo{},
		ReplayInstalls: map[string]ReplayInstall{},
	}
}

func Load(path, projectDir string) (*Config, error) {
	c := DefaultConfig(projectDir)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read manager settings: %w", err)
	}
	if err = json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("invalid manager settings in %q: %w", path, err)
	}
	if c.VoiceScans == nil {
		c.VoiceScans = map[string]VoiceScan{}
	}
	if c.Installs == nil {
		c.Installs = map[string]InstalledDemo{}
	}
	if c.ReplayInstalls == nil {
		c.ReplayInstalls = map[string]ReplayInstall{}
	}
	if c.OutputDir == "" {
		c.OutputDir = filepath.Join(projectDir, "output")
	}
	if c.ReplayMode == "" {
		c.ReplayMode = parser.ModeAll
	}
	if c.VoiceMode == "" {
		c.VoiceMode = parser.VoiceIndex
	}
	return c, nil
}

func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".demo-manager-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("save manager settings: %w", err)
	}
	return nil
}

func canonical(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("directory not configured")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func resolveCanonicalPath(path string) (string, error) {
	abs, err := canonical(path)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(real), nil
	}
	cur := abs
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			if real, err := filepath.EvalSymlinks(cur); err == nil {
				parts := append([]string{real}, tail...)
				return filepath.Clean(filepath.Join(parts...)), nil
			}
			return abs, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// PathKey returns a canonical normalized map/comparison key across OS case and
// Windows 8.3 short-path aliases.
func PathKey(path string) string {
	cleaned, err := resolveCanonicalPath(path)
	if err != nil {
		cleaned = filepath.Clean(path)
	}
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned
}

func pathKey(path string) string {
	return PathKey(path)
}

func isInside(root, child string) bool {
	base, err := resolveCanonicalPath(root)
	if err != nil {
		return false
	}
	target, err := resolveCanonicalPath(child)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func resolveExistingDir(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), "\"")
	abs, err := canonical(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", path)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return real, nil
}

// Users may choose either the legacy CS:GO installation root or its csgo
// content folder. Intentionally reject CS2's game/csgo folder.
func ResolveGameDir(path string) (string, error) {
	dir, err := resolveExistingDir(path)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(filepath.Base(dir), "csgo") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "game") {
		return "", fmt.Errorf("CS2 game/csgo is not the legacy CS:GO demo directory: %s", dir)
	}
	child := filepath.Join(dir, "csgo")
	if info, err := os.Stat(child); err == nil && info.IsDir() {
		return resolveExistingDir(child)
	}
	return dir, nil
}

func (c *Config) SetGameDir(path string) error {
	dir, err := ResolveGameDir(path)
	if err != nil {
		return err
	}
	if c.LibraryDir != "" && (pathKey(dir) == pathKey(c.LibraryDir) || isInside(c.LibraryDir, dir) || isInside(dir, c.LibraryDir)) {
		return errors.New("game and library directories must not overlap")
	}
	c.GameDir = dir
	return nil
}

func (c *Config) SetLibraryDir(path string) error {
	dir, err := resolveExistingDir(path)
	if err != nil {
		return err
	}
	if c.GameDir != "" && (pathKey(dir) == pathKey(c.GameDir) || isInside(c.GameDir, dir) || isInside(dir, c.GameDir)) {
		return errors.New("game and library directories must not overlap")
	}
	c.LibraryDir = dir
	return nil
}

func (c *Config) ScanStatus(path string, info os.FileInfo) string {
	entry, ok := c.VoiceScans[pathKey(path)]
	if !ok || entry.Size != info.Size() || entry.ModifiedNS != info.ModTime().UnixNano() {
		return "未检查"
	}
	if entry.Error != "" {
		return "检查失败"
	}
	if entry.Packets > 0 {
		return fmt.Sprintf("有语音 (%d包)", entry.Packets)
	}
	return "无语音包"
}

// Copies retain identical bytes; transfer valid scan evidence to the copy.
func (c *Config) copyVoiceCache(source, destination string) {
	fromInfo, err := os.Stat(source)
	if err != nil {
		return
	}
	entry, ok := c.VoiceScans[pathKey(source)]
	if !ok || entry.Size != fromInfo.Size() || entry.ModifiedNS != fromInfo.ModTime().UnixNano() {
		return
	}
	toInfo, err := os.Stat(destination)
	if err != nil {
		return
	}
	entry.Size = toInfo.Size()
	entry.ModifiedNS = toInfo.ModTime().UnixNano()
	c.VoiceScans[pathKey(destination)] = entry
}

func (c *Config) ScanVoice(path string) (VoiceScan, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return VoiceScan{}, err
	}
	if !stat.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".dem") {
		return VoiceScan{}, errors.New("only regular .dem files can be inspected")
	}
	result, probeErr := parser.ProbeDemoVoice(path)
	entry := VoiceScan{
		Size: stat.Size(), ModifiedNS: stat.ModTime().UnixNano(),
		Packets: result.PacketCount, EncodedSize: result.EncodedBytes, Map: result.Map,
		ScannedAt: time.Now().Format(time.RFC3339),
	}
	if probeErr != nil {
		entry.Error = probeErr.Error()
	}
	c.VoiceScans[pathKey(path)] = entry
	return entry, probeErr
}
