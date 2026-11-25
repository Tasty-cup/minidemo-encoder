package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// A missing mode is parsed before installation. Existing outputs are
// validated rather than silently regenerated or overwritten.
func (s *Service) installReplay(req jobRequest, id string) error {
	mode := parser.PlaybackMode(req.Mode)
	s.mu.Lock()
	outputRoot := s.config.OutputDir
	plan, err := s.config.PlanReplay(req.Path, mode)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for _, entry := range plan.Modes {
		if entry.Status == "blocked" {
			return fmt.Errorf("%s 目标位置不是目录或是链接，无法安全安装：%s", entry.Mode, entry.Destination)
		}
		if entry.Status != "missing" {
			continue
		}
		path := filepath.Join(outputRoot, string(entry.Mode), plan.Map, plan.Demo)
		needParse := false
		if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
			needParse = true
		} else if statErr != nil {
			return statErr
		} else if valErr := parser.ValidateReplayModeDir(path, entry.Mode); valErr != nil {
			// An incomplete or broken previous output directory should be reparsed
			// cleanly rather than failing validation during installation.
			needParse = true
		}
		if needParse {
			s.updateJob(id, fmt.Sprintf("地图 %s · %s 缺少有效的 %s 解析结果，正在自动解析…", plan.Map, plan.Demo, entry.Mode), 0, 2)
			if err := parser.Run(req.Path, parser.Options{
				Mode: entry.Mode, OutputRoot: outputRoot, Voice: parser.VoiceOff,
			}); err != nil {
				return fmt.Errorf("解析 %s 失败: %w", entry.Mode, err)
			}
		}
	}
	s.updateJob(id, fmt.Sprintf("正在校验并安装：%s / %s", plan.Map, plan.Demo), 1, 2)
	s.mu.Lock()
	installed, skipped, err := s.config.InstallMissingReplay(req.Path, mode, s.configPath)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	var added, existing []string
	for _, rec := range installed {
		added = append(added, string(rec.Mode))
	}
	for _, rec := range skipped {
		existing = append(existing, string(rec.Mode))
	}
	message := fmt.Sprintf("地图 %s · Demo %s：", plan.Map, plan.Demo)
	if len(added) > 0 {
		message += "已新安装 " + strings.Join(added, " + ")
	} else {
		message += "未新安装任何回放"
	}
	if len(existing) > 0 {
		message += "；" + strings.Join(existing, " + ") + " 已在游戏中，未覆盖。需要更新时请先在「已安装的回放」中验证并纳入管理、卸载旧预设。"
	}
	s.updateJob(id, message, 2, 2)
	return nil
}
