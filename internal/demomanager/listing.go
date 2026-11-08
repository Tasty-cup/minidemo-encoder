package demomanager

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type DemoItem struct {
	Path     string
	Relative string
	Size     int64
	Modified time.Time
	Info     os.FileInfo
}

type VoiceOutput struct {
	Demo      string
	Map       string
	Status    string
	Packets   int
	TurnCount int
	Files     []string
	Dir       string
}

func collectDemos(root string, recursively bool) ([]DemoItem, error) {
	if root == "" {
		return nil, fmt.Errorf("directory not configured")
	}
	resolved, err := resolveExistingDir(root)
	if err != nil {
		return nil, err
	}
	out := make([]DemoItem, 0)
	err = filepath.WalkDir(resolved, func(path string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(resolved, path)
		if err != nil {
			return err
		}
		if item.IsDir() {
			if path == resolved {
				return nil
			}
			if !recursively {
				return filepath.SkipDir
			}
			// Only index a reasonable number of nested demo folders.
			if strings.Count(filepath.ToSlash(relative), "/") >= 8 {
				return filepath.SkipDir
			}
			return nil
		}
		if item.Type()&os.ModeSymlink != 0 || !strings.EqualFold(filepath.Ext(item.Name()), ".dem") {
			return nil
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		out = append(out, DemoItem{Path: path, Relative: relative, Size: info.Size(), Modified: info.ModTime(), Info: info})
		if len(out) > 10000 {
			return fmt.Errorf("too many demos under %q (limit 10000)", root)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Relative) < strings.ToLower(out[j].Relative)
	})
	return out, nil
}

func (c *Config) LibraryDemos() ([]DemoItem, error) {
	return collectDemos(c.LibraryDir, true)
}

func (c *Config) GameDemos() ([]DemoItem, error) {
	root, err := resolveExistingDir(c.GameDir)
	if err != nil {
		return nil, err
	}
	var demos []DemoItem
	for _, folder := range []string{"", "replays", "downloaded_demos"} {
		path := filepath.Join(root, folder)
		if folder != "" {
			stat, err := os.Stat(path)
			if err != nil || !stat.IsDir() {
				continue
			}
		}
		items, err := collectDemos(path, false)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			relative, err := filepath.Rel(root, item.Path)
			if err != nil {
				return nil, err
			}
			item.Relative = relative
			demos = append(demos, item)
		}
	}
	sort.Slice(demos, func(i, j int) bool {
		return strings.ToLower(demos[i].Relative) < strings.ToLower(demos[j].Relative)
	})
	return demos, nil
}

func (c *Config) ExportedVoices() ([]VoiceOutput, error) {
	root := filepath.Join(c.OutputDir, "voice")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return []VoiceOutput{}, nil
	} else if err != nil {
		return nil, err
	}
	maps, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []VoiceOutput
	for _, mapDir := range maps {
		if !mapDir.IsDir() {
			continue
		}
		demos, err := os.ReadDir(filepath.Join(root, mapDir.Name()))
		if err != nil {
			return nil, err
		}
		for _, demoDir := range demos {
			if !demoDir.IsDir() {
				continue
			}
			dir := filepath.Join(root, mapDir.Name(), demoDir.Name())
			content, err := os.ReadFile(filepath.Join(dir, "voice.json"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			var m struct {
				Demo        string   `json:"demo"`
				Map         string   `json:"map"`
				Status      string   `json:"status"`
				PacketCount int      `json:"packet_count"`
				AudioFiles  []string `json:"audio_files"`
				Turns       []any    `json:"turns"`
			}
			if err = json.Unmarshal(content, &m); err != nil {
				return nil, fmt.Errorf("parse voice manifest %s: %w", dir, err)
			}
			v := VoiceOutput{Demo: m.Demo, Map: m.Map, Status: m.Status, Packets: m.PacketCount, TurnCount: len(m.Turns), Dir: dir}
			for _, name := range m.AudioFiles {
				if name == "" || filepath.Base(name) != name || !strings.EqualFold(filepath.Ext(name), ".wav") {
					continue
				}
				info, err := os.Stat(filepath.Join(dir, name))
				if err == nil && info.Mode().IsRegular() && info.Size() > 44 {
					v.Files = append(v.Files, name)
				}
			}
			sort.Strings(v.Files)
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if strings.EqualFold(out[i].Demo, out[j].Demo) {
			return out[i].Map < out[j].Map
		}
		return strings.ToLower(out[i].Demo) < strings.ToLower(out[j].Demo)
	})
	return out, nil
}

func FindExportedVoice(outputs []VoiceOutput, demo DemoItem) []VoiceOutput {
	name := strings.TrimSuffix(filepath.Base(demo.Path), filepath.Ext(demo.Path))
	var matched []VoiceOutput
	for _, item := range outputs {
		if strings.EqualFold(item.Demo, name) {
			matched = append(matched, item)
		}
	}
	return matched
}
