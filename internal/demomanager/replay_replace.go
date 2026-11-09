package demomanager

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// ReplaceManagedReplay atomically replaces only an unchanged, manager-owned
// replay with an already analyzed mode. The old installation stays outside
// the replay selection tree as a backup. Voice packs are separate and never
// touched. Callers must ensure the game is closed before invoking this.
func (c *Config) ReplaceManagedReplay(demoPath string, mode parser.PlaybackMode, configPath string) (ReplayInstall, string, error) {
	if mode != parser.ModeFull && mode != parser.ModePreGame {
		return ReplayInstall{}, "", errors.New("replace requires a single mode (full or pregame)")
	}
	sources, err := c.ReplaySources(demoPath, mode)
	if err != nil {
		return ReplayInstall{}, "", err
	}
	if len(sources) != 1 {
		return ReplayInstall{}, "", errors.New("replay source should have exactly one mode")
	}
	src := sources[0]
	old, ok := c.installedReplayByPath(src.Destination)
	if !ok {
		return ReplayInstall{}, "", errors.New("existing replay is not managed; refusing replacement")
	}
	if err := c.ValidateManagedReplay(old); err != nil {
		return ReplayInstall{}, "", fmt.Errorf("original replay verification failed: %w", err)
	}
	files, err := regularReplayFiles(src.Path)
	if err != nil {
		return ReplayInstall{}, "", fmt.Errorf("replacement validation failed: %w", err)
	}
	if replayFilesEqual(files, old.Files) {
		return ReplayInstall{}, "", errors.New("replacement REC files are identical to the installed preset")
	}
	root, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return ReplayInstall{}, "", err
	}
	stage, err := os.MkdirTemp(root, ".replay-update-stage-*")
	if err != nil {
		return ReplayInstall{}, "", err
	}
	defer removeOwnedReplayTree(stage)
	if err := copyReplayFiles(src.Path, stage, files); err != nil {
		return ReplayInstall{}, "", fmt.Errorf("staging replacement: %w", err)
	}
	backup, err := os.MkdirTemp(root, ".replay-replaced-*")
	if err != nil {
		return ReplayInstall{}, "", err
	}
	if err := os.Remove(backup); err != nil {
		return ReplayInstall{}, "", err
	}
	if err := renameReplayWithRetry(src.Destination, backup); err != nil {
		return ReplayInstall{}, "", fmt.Errorf("cannot move original replay out of active selection; close the game and retry: %w", err)
	}
	if err := os.Rename(stage, src.Destination); err != nil {
		if restore := renameReplayWithRetry(backup, src.Destination); restore != nil {
			return ReplayInstall{}, backup, fmt.Errorf("publish failed: %w; original replay preserved in %s but auto-restore failed: %v", err, backup, restore)
		}
		return ReplayInstall{}, "", fmt.Errorf("publish failed, restored original replay: %w", err)
	}
	replacement := ReplayInstall{
		Mode: src.Mode, Map: src.Map, Demo: src.Demo, Source: src.Path,
		Destination: src.Destination, GameRoot: c.GameDir, Files: files,
		InstalledAt: time.Now().Format(time.RFC3339),
	}
	key := pathKey(src.Destination)
	c.ReplayInstalls[key] = replacement
	if err := c.Save(configPath); err != nil {
		c.ReplayInstalls[key] = old
		if restoreStageErr := os.Rename(src.Destination, stage); restoreStageErr != nil {
			return ReplayInstall{}, backup, fmt.Errorf("cannot save registry: %w; new replay at %s, original backup at %s; rollback error: %v", err, src.Destination, backup, restoreStageErr)
		}
		if restoreErr := renameReplayWithRetry(backup, src.Destination); restoreErr != nil {
			return ReplayInstall{}, backup, fmt.Errorf("cannot save registry: %w; original backup at %s; restore failed: %v", err, backup, restoreErr)
		}
		return ReplayInstall{}, "", fmt.Errorf("registry save failed; restored original replay: %w", err)
	}
	return replacement, backup, nil
}

func replayFilesEqual(a, b []ReplayFile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Relative != b[i].Relative || a[i].SHA256 != b[i].SHA256 || a[i].Size != b[i].Size {
			return false
		}
	}
	return true
}
