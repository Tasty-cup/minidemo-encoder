package demomanager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// ExistingReplay describes a preset on disk, including those copied manually.
// Unmanaged presets are never eligible for deletion without explicit adoption.
type ExistingReplay struct {
	Mode        parser.PlaybackMode `json:"mode"`
	Map         string              `json:"map"`
	Demo        string              `json:"demo"`
	Destination string              `json:"destination"`
	Managed     bool                `json:"managed"`
}

func (c *Config) ExistingReplays() ([]ExistingReplay, error) {
	if c.GameDir == "" {
		return []ExistingReplay{}, nil
	}
	root, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return nil, err
	}
	var result []ExistingReplay
	for _, mode := range []parser.PlaybackMode{parser.ModeFull, parser.ModePreGame} {
		modeDir := filepath.Join(root, string(mode))
		maps, err := os.ReadDir(modeDir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, m := range maps {
			if !m.IsDir() || m.Type()&os.ModeSymlink != 0 || strings.HasPrefix(m.Name(), ".") {
				continue
			}
			mapPath := filepath.Join(modeDir, m.Name())
			demos, err := os.ReadDir(mapPath)
			if err != nil {
				return nil, err
			}
			for _, demo := range demos {
				if !demo.IsDir() || demo.Type()&os.ModeSymlink != 0 || strings.HasPrefix(demo.Name(), ".") {
					continue
				}
				dest := filepath.Join(mapPath, demo.Name())
				if !isInside(root, dest) {
					continue
				}
				_, tracked := c.ReplayInstalls[pathKey(dest)]
				result = append(result, ExistingReplay{
					Mode: mode, Map: m.Name(), Demo: demo.Name(),
					Destination: dest, Managed: tracked,
				})
				if len(result) > 10000 {
					return nil, errors.New("too many installed Bot Replay presets to list")
				}
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Destination) < strings.ToLower(result[j].Destination)
	})
	if result == nil {
		return []ExistingReplay{}, nil
	}
	return result, nil
}

// AdoptReplay registers an existing compatible preset after explicit user
// confirmation. This does not touch the files. Once adopted, uninstall still
// requires every file to match its original SHA-256 manifest.
func (c *Config) AdoptReplay(destination, configPath string) error {
	all, err := c.ExistingReplays()
	if err != nil {
		return err
	}
	var existing *ExistingReplay
	for i := range all {
		if pathKey(all[i].Destination) == pathKey(destination) {
			existing = &all[i]
			break
		}
	}
	if existing == nil {
		return errors.New("selected replay does not exist in the current game directory")
	}
	if existing.Managed {
		return errors.New("replay is already managed")
	}
	dir, err := resolveExistingDir(existing.Destination)
	if err != nil {
		return err
	}
	if pathKey(dir) != pathKey(existing.Destination) {
		return errors.New("replay directory resolves outside the selected location")
	}
	// Manually installed legacy presets may lack modern encoder JSON files.
	// Validate the REC layout and header, then hash everything that exists.
	files, err := regularReplayFiles(dir)
	if err != nil {
		return fmt.Errorf("cannot manage incomplete replay: %w", err)
	}
	key := pathKey(dir)
	c.ReplayInstalls[key] = ReplayInstall{
		Mode: existing.Mode, Map: existing.Map, Demo: existing.Demo,
		Destination: dir, GameRoot: c.GameDir, Files: files,
		InstalledAt: time.Now().Format(time.RFC3339),
	}
	if err := c.Save(configPath); err != nil {
		delete(c.ReplayInstalls, key)
		return err
	}
	return nil
}
