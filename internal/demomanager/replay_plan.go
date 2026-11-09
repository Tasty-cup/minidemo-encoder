package demomanager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// ReplayModePlan is a read-only preview. "existing" does not mean that the
// installed files match the current encoder output: the tool never assumes it
// can overwrite something just because the map and Demo names match.
type ReplayModePlan struct {
	Mode        parser.PlaybackMode `json:"mode"`
	Status      string              `json:"status"` // missing, managed, existing, blocked
	OutputReady bool                `json:"output_ready"`
	Destination string              `json:"destination"`
	Voice       ReplayGameVoicePlan `json:"voice"`
}

type ReplayInstallPlan struct {
	Map   string            `json:"map"`
	Demo  string            `json:"demo"`
	Modes []ReplayModePlan  `json:"modes"`
	Voice ReplayVoiceSource `json:"voice"`
}

// PlanReplay only reads the header and filesystem metadata. It does not parse
// demos, hash large recordings, or change the local game or installation log.
func (c *Config) PlanReplay(demoPath string, mode parser.PlaybackMode) (ReplayInstallPlan, error) {
	modes, err := replayModes(mode)
	if err != nil {
		return ReplayInstallPlan{}, err
	}
	mapName, demoName, err := parser.ReplayOutputIdentity(demoPath)
	if err != nil {
		return ReplayInstallPlan{}, err
	}
	if c.GameDir == "" {
		return ReplayInstallPlan{}, errors.New("请先设置 CS:GO Legacy 游戏目录")
	}
	root, err := ReplayDataRoot(c.GameDir)
	if err != nil {
		return ReplayInstallPlan{}, err
	}
	plan := ReplayInstallPlan{Map: mapName, Demo: demoName, Modes: make([]ReplayModePlan, 0, len(modes))}
	plan.Voice = c.InspectVoiceSource(mapName, demoName)
	for _, m := range modes {
		destination := filepath.Join(root, string(m), mapName, demoName)
		if !isInside(root, destination) {
			return ReplayInstallPlan{}, errors.New("回放目标路径超出 SourceMod 目录")
		}
		entry := ReplayModePlan{Mode: m, Destination: destination, Status: "missing"}
		entry.Voice = c.InspectGameVoice(string(m), mapName, demoName)
		source := filepath.Join(c.OutputDir, string(m), mapName, demoName)
		if info, statErr := os.Stat(source); statErr == nil {
			entry.OutputReady = info.IsDir()
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return ReplayInstallPlan{}, fmt.Errorf("无法检查 %s 解析结果：%w", m, statErr)
		}

		if info, statErr := os.Lstat(destination); statErr == nil {
			switch {
			case !info.IsDir() || info.Mode()&os.ModeSymlink != 0:
				entry.Status = "blocked"
			case c.hasValidReplayRecord(destination):
				entry.Status = "managed"
			default:
				entry.Status = "existing"
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return ReplayInstallPlan{}, fmt.Errorf("无法检查 %s 目标目录：%w", m, statErr)
		}
		plan.Modes = append(plan.Modes, entry)
	}
	return plan, nil
}

func (c *Config) hasValidReplayRecord(destination string) bool {
	rec, ok := c.installedReplayByPath(destination)
	return ok && pathKey(rec.GameRoot) == pathKey(c.GameDir)
}

// InstallMissingReplay performs a safe partial installation: existing modes
// are never touched, while the missing mode(s) are installed atomically with
// the strict InstallReplay path. A concurrent appearance is still refused.
func (c *Config) InstallMissingReplay(demoPath string, mode parser.PlaybackMode, configPath string) ([]ReplayInstall, []ReplayModePlan, error) {
	plan, err := c.PlanReplay(demoPath, mode)
	if err != nil {
		return nil, nil, err
	}
	var skipped []ReplayModePlan
	var pending []parser.PlaybackMode
	for _, entry := range plan.Modes {
		if entry.Status == "blocked" {
			return nil, nil, fmt.Errorf("%s 的目标位置不是普通目录，不能覆盖：%s", entry.Mode, entry.Destination)
		}
		if entry.Status == "missing" {
			pending = append(pending, entry.Mode)
		} else {
			skipped = append(skipped, entry)
		}
	}
	if len(pending) == 0 {
		return []ReplayInstall{}, skipped, nil
	}
	toInstall := pending[0]
	if len(pending) == 2 {
		toInstall = parser.ModeAll
	}
	installed, err := c.InstallReplay(demoPath, toInstall, configPath)
	if err != nil {
		return nil, nil, err
	}
	return installed, skipped, nil
}
