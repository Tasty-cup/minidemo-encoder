package demomanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// AdoptVoicePack records existing, complete manual sound/botrec assets so they
// can later be removed by the same SHA-256 guarded uninstall path. Adoption
// does not change the audio or require a decoded source WAV. Partial packs,
// directory links, and already managed packs are always refused.
func (c *Config) AdoptVoicePack(demoPath string, mode parser.PlaybackMode) (int, error) {
	if mode != parser.ModeFull && mode != parser.ModePreGame {
		return 0, errors.New("语音仅支持 full 或 pregame")
	}
	mapName, demoName, err := parser.ReplayOutputIdentity(demoPath)
	if err != nil {
		return 0, err
	}
	root, err := safeExistingVoiceRoot(c.GameDir)
	if err != nil {
		return 0, err
	}
	target := filepath.Join(root, string(mode), mapName, demoName)
	if err := verifyVoicePath(root, target, true); err != nil {
		return 0, err
	}
	markerPath := filepath.Join(target, voiceOwnershipFile)
	if _, err := os.Lstat(markerPath); err == nil {
		return 0, errors.New("该语音预设已经有管理标记，不会重复纳入")
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	status := c.InspectGameVoice(string(mode), mapName, demoName)
	if status.Status != "ready" || status.Clips <= 0 {
		return 0, fmt.Errorf("已有游戏语音不完整（%s，%d个音频缺失），不能安全纳入管理", status.Status, status.Missing)
	}
	files, err := scanInstalledReplay(target)
	if err != nil {
		return 0, err
	}
	if len(files) < 2 || len(files) > 20000 {
		return 0, errors.New("现有声音文件数量异常，拒绝纳入管理")
	}
	seenManifest := false
	for _, file := range files {
		if file.Relative == "voice_info.json" {
			seenManifest = true
		}
		if file.Relative == voiceOwnershipFile {
			return 0, errors.New("管理标记已存在")
		}
	}
	if !seenManifest {
		return 0, errors.New("缺少 voice_info.json，不能纳入管理")
	}
	marker := voiceOwnership{Version: 1, Mode: mode, Map: mapName, Demo: demoName, Files: files}
	raw, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(markerPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return 0, fmt.Errorf("创建管理清单失败（可能已被其他程序占用）: %w", err)
	}
	_, writeErr := f.Write(raw)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(markerPath)
		return 0, fmt.Errorf("保存语音管理清单失败: %v, %v", writeErr, closeErr)
	}
	return status.Clips, nil
}
