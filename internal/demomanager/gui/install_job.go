package gui

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// A missing mode is parsed before installation. Existing outputs are
// validated rather than silently regenerated or overwritten.
func (s *Service) installReplay(req jobRequest, id string) error {
	mode := parser.PlaybackMode(req.Mode)
	s.mu.Lock()
	outputRoot := s.config.OutputDir
	s.mu.Unlock()
	mapName, demoName, err := parser.ReplayOutputIdentity(req.Path)
	if err != nil {
		return err
	}
	var modes []parser.PlaybackMode
	if mode == parser.ModeAll {
		modes = []parser.PlaybackMode{parser.ModePreGame, parser.ModeFull}
	} else {
		modes = []parser.PlaybackMode{mode}
	}
	for _, required := range modes {
		path := filepath.Join(outputRoot, string(required), mapName, demoName)
		if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
			s.updateJob(id, fmt.Sprintf("未找到 %s 回放，正在从 Demo 自动解析…", required), 0, 2)
			if err := parser.Run(req.Path, parser.Options{
				Mode: required, OutputRoot: outputRoot, Voice: parser.VoiceOff,
			}); err != nil {
				return fmt.Errorf("解析 %s 失败: %w", required, err)
			}
		} else if statErr != nil {
			return statErr
		}
	}
	s.updateJob(id, "正在校验并部署到 SourceMod/botmimic…", 1, 2)
	s.mu.Lock()
	installed, err := s.config.InstallReplay(req.Path, mode, s.configPath)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.updateJob(id, fmt.Sprintf("已安装 %d 个回放模式：%s / %s", len(installed), mapName, demoName), 2, 2)
	return nil
}
