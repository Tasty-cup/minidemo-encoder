package demomanager

import (
	"errors"
	"fmt"
	"github.com/hx-w/minidemo-encoder/internal/parser"
	"os"
	"path/filepath"
)

// UninstallVoicePack refuses any preset that lacks the manager's hash-verified
// file manifest, contains extra files, or has modified audio. Original WAV,
// Demo, REC and other sound presets are never removed.
func (c *Config) UninstallVoicePack(demoPath string, mode parser.PlaybackMode) error {
	if mode != parser.ModeFull && mode != parser.ModePreGame {
		return errors.New("无效游戏语音模式")
	}
	mapName, demoName, err := parser.ReplayOutputIdentity(demoPath)
	if err != nil {
		return err
	}
	root, err := safeExistingVoiceRoot(c.GameDir)
	if err != nil {
		return err
	}
	target := filepath.Join(root, string(mode), mapName, demoName)
	if err := verifyVoicePath(root, target, true); err != nil {
		return err
	}
	var marker voiceOwnership
	if err := boundedJSON(filepath.Join(target, voiceOwnershipFile), 32<<20, &marker); err != nil {
		return fmt.Errorf("只允许卸载 Demo Studio 自己生成且能校验的语音预设：%w", err)
	}
	if marker.Version != 1 || marker.Mode != mode || marker.Map != mapName || marker.Demo != demoName {
		return errors.New("语音预设的来源标记与当前回放不匹配")
	}
	files, err := scanInstalledReplay(target)
	if err != nil {
		return err
	}
	actual := make([]ReplayFile, 0, len(files))
	for _, f := range files {
		if f.Relative != voiceOwnershipFile {
			actual = append(actual, f)
		}
	}
	if len(actual) != len(marker.Files) {
		return errors.New("语音目录中有新增或遗失的文件，拒绝自动删除")
	}
	for i := range actual {
		if actual[i].Relative != marker.Files[i].Relative || actual[i].Size != marker.Files[i].Size ||
			actual[i].SHA256 != marker.Files[i].SHA256 {
			return fmt.Errorf("语音文件已变更（%s），拒绝自动删除", actual[i].Relative)
		}
	}
	trash, err := os.MkdirTemp(root, ".voice-uninstall-*")
	if err != nil {
		return err
	}
	if err := os.Remove(trash); err != nil {
		return err
	}
	if err := os.Rename(target, trash); err != nil {
		return err
	}
	if err := os.RemoveAll(trash); err != nil {
		return fmt.Errorf("语音目录已退出回放，但临时清理失败：%w", err)
	}
	return nil
}
