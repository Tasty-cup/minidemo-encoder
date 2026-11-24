package gui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func (s *Service) jobs(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req jobRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch req.Operation {
	case "scan", "analyze", "voice-decode", "entity-audit", "replay-install", "voice-install", "voice-adopt", "voice-uninstall", "replay-adopt", "replay-uninstall", "legacy-uninstall", "import", "batch-scan":
	default:
		writeError(w, http.StatusBadRequest, "未知操作")
		return
	}
	if req.Scope != "library" && req.Scope != "game" && req.Scope != "installed" {
		writeError(w, http.StatusBadRequest, "请选择素材库或游戏 Demo")
		return
	}
	if (req.Operation == "replay-install" || req.Operation == "voice-install" || req.Operation == "voice-adopt" || req.Operation == "voice-uninstall") && req.Scope != "library" ||
		(req.Operation == "replay-adopt" || req.Operation == "replay-uninstall" || req.Operation == "legacy-uninstall") && req.Scope != "installed" ||
		req.Operation == "import" && req.Scope != "game" ||
		(req.Operation == "analyze" || req.Operation == "voice-decode" || req.Operation == "entity-audit" || req.Operation == "scan" || req.Operation == "batch-scan") && req.Scope == "installed" ||
		(req.Operation == "voice-decode" || req.Operation == "entity-audit") && req.Scope != "library" {
		writeError(w, http.StatusBadRequest, "该操作不支持此来源")
		return
	}
	// Resolve the path from a fresh validated directory listing. The web
	// page cannot use arbitrary file system paths as action arguments.
	s.mu.Lock()
	if req.Operation == "replay-uninstall" {
		if _, ok := s.config.ReplayInstalls[demomanager.PathKey(req.Path)]; !ok {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "找不到本工具安装的回放记录")
			return
		}
	} else if req.Operation == "replay-adopt" {
		existing, err := s.config.ExistingReplays()
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		found := false
		for _, item := range existing {
			if demomanager.PathKey(item.Destination) == demomanager.PathKey(req.Path) && !item.Managed {
				found = true
				break
			}
		}
		if !found {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "回放不是当前游戏中的未管理预设")
			return
		}
	} else if req.Operation == "legacy-uninstall" {
		if _, ok := s.config.Installs[demomanager.PathKey(req.Path)]; !ok {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "找不到旧版 .dem 安装记录")
			return
		}
	} else if req.Operation != "batch-scan" {
		item, err := s.chosenItem(req.Scope, req.Path)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Path = item.Path
	} else {
		if req.Scope == "library" && s.config.LibraryDir == "" ||
			req.Scope == "game" && s.config.GameDir == "" {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "请先配置目录")
			return
		}
	}
	s.mu.Unlock()
	if req.Operation == "replay-install" && req.Mode != "all" && req.Mode != "full" && req.Mode != "pregame" {
		writeError(w, http.StatusBadRequest, "请选择 full、pregame 或全部")
		return
	}
	if (req.Operation == "voice-install" || req.Operation == "voice-adopt" || req.Operation == "voice-uninstall") && req.Mode != "full" && req.Mode != "pregame" {
		writeError(w, http.StatusBadRequest, "游戏语音请单独选择 full 或 pregame")
		return
	}
	id, err := randomSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.jobsMu.Lock()
	if s.job != nil && s.job.State == "running" {
		s.jobsMu.Unlock()
		writeError(w, http.StatusConflict, "上一个任务仍在运行")
		return
	}
	job := &Job{
		ID: id[:12], Operation: req.Operation, State: "running", Message: "准备开始…",
		Started: time.Now().Format(time.RFC3339),
	}
	s.job = job
	response := *job
	s.jobsMu.Unlock()
	go s.execute(req, job.ID)
	writeJSON(w, http.StatusAccepted, response)
}

func (s *Service) jobStatus(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	s.jobsMu.Lock()
	var copyJob *Job
	if s.job != nil {
		copyValue := *s.job
		copyJob = &copyValue
	}
	s.jobsMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{"job": copyJob})
}

func (s *Service) updateJob(id, message string, current, total int) {
	s.jobsMu.Lock()
	if s.job != nil && s.job.ID == id {
		s.job.Message, s.job.Current, s.job.Total = message, current, total
	}
	s.jobsMu.Unlock()
}

func (s *Service) endJob(id string, err error) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if s.job == nil || s.job.ID != id {
		return
	}
	s.job.Finished = time.Now().Format(time.RFC3339)
	if err != nil {
		s.job.State, s.job.Error = "error", err.Error()
		s.job.Message = "操作未完成"
	} else {
		s.job.State = "done"
		if s.job.Message == "" {
			s.job.Message = "完成"
		}
	}
}

func (s *Service) execute(req jobRequest, id string) {
	var err error
	defer func() {
		if panicValue := recover(); panicValue != nil {
			err = fmt.Errorf("任务内部异常: %v", panicValue)
		}
		s.endJob(id, err)
	}()
	switch req.Operation {
	case "scan":
		s.updateJob(id, "正在检查 Demo 的语音数据包…", 0, 1)
		s.mu.Lock()
		// ScanVoice also updates scan cache and retains errors instead of
		// classifying corrupted Demo files as simply voice-free.
		result, probeErr := s.config.ScanVoice(req.Path)
		saveErr := s.config.Save(s.configPath)
		s.mu.Unlock()
		if probeErr != nil {
			err = fmt.Errorf("扫描失败（已记录）: %w", probeErr)
			return
		}
		if saveErr != nil {
			err = saveErr
			return
		}
		if result.Packets > 0 {
			s.updateJob(id, fmt.Sprintf("检测到 %d 个语音数据包", result.Packets), 1, 1)
		} else {
			s.updateJob(id, "完整扫描成功：未检测到语音数据包", 1, 1)
		}
	case "analyze":
		s.mu.Lock()
		options := parser.Options{
			Mode: s.config.ReplayMode, Voice: s.config.VoiceMode,
			OutputRoot: s.config.OutputDir, VoiceExtractor: s.config.VoiceExtractor,
		}
		s.mu.Unlock()
		s.updateJob(id, "正在解析 Demo，可能需要一段时间…", 0, 1)
		err = parser.Run(req.Path, options)
		if err == nil {
			s.updateJob(id, "解析完成，输出已写入："+options.OutputRoot, 1, 1)
		}
	case "voice-decode":
		s.mu.Lock()
		output := s.config.OutputDir
		decoder := s.config.VoiceExtractor
		s.mu.Unlock()
		mapName, demoName, identityErr := parser.ReplayOutputIdentity(req.Path)
		if identityErr != nil {
			err = identityErr
			return
		}
		mode := parser.ModeFull
		if _, statErr := os.Stat(filepath.Join(output, "full", mapName, demoName, "rounds.json")); statErr != nil {
			mode = parser.ModePreGame
			if _, preErr := os.Stat(filepath.Join(output, "pregame", mapName, demoName, "rounds.json")); preErr != nil {
				err = errors.New("请先解析此 Demo 的 full 或 pregame，才能对齐语音时间轴")
				return
			}
		}
		s.updateJob(id, "正在仅解析语音和分人 WAV，已有 REC 保持不变…", 0, 1)
		err = parser.RunVoiceOnly(req.Path, parser.Options{Mode: mode, OutputRoot: output,
			Voice: parser.VoiceSplitFull, VoiceExtractor: decoder})
		if err == nil {
			s.updateJob(id, "分人 WAV 解码完成；现在可以在安装预览中生成游戏语音", 1, 1)
		}
	case "entity-audit":
		s.mu.Lock()
		output := s.config.OutputDir
		s.mu.Unlock()
		mapName, demoName, identityErr := parser.ReplayOutputIdentity(req.Path)
		if identityErr != nil {
			err = identityErr
			return
		}
		mode := parser.ModeFull
		if _, statErr := os.Stat(filepath.Join(output, "full", mapName, demoName, "rounds.json")); statErr != nil {
			mode = parser.ModePreGame
			if _, preErr := os.Stat(filepath.Join(output, "pregame", mapName, demoName, "rounds.json")); preErr != nil {
				err = errors.New("请先解析此 Demo 的 full 或 pregame 正式回合")
				return
			}
		}
		s.updateJob(id, "正在扫描同一武器实体的掉落/拾取证据，不改变已有 REC…", 0, 1)
		var result parser.EntityEquipmentEvidence
		result, err = parser.AnalyzeEntityEquipmentOnly(req.Path, output, mode)
		if err == nil {
			s.updateJob(id, fmt.Sprintf(
				"观察 %d 个装备事件；同实体确认枪械转移 %d 次、C4 转移 %d 次；未配对掉落 %d 次、拾取 %d 次（不等于无人拾枪）；见 entity-audit",
				len(result.Observations), result.WeaponTransfers, result.ObjectiveTransfers, result.UnpairedDrops, result.UnpairedPickups), 1, 1)
		}
	case "replay-install":
		err = s.installReplay(req, id)
	case "voice-install":
		s.updateJob(id, "正在检查游戏语音音轨…", 0, 1)
		s.mu.Lock()
		config := *s.config
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), demomanager.VoiceInstallTimeout())
		defer cancel()
		var result demomanager.VoiceInstallResult
		result, err = config.InstallVoicePack(ctx, req.Path, parser.PlaybackMode(req.Mode),
			func(done, total int) {
				s.updateJob(id, fmt.Sprintf("正在生成游戏语音片段 %d/%d…", done, total), done, total)
			})
		if err == nil {
			s.updateJob(id, fmt.Sprintf("已安装 %d 段 %s 游戏语音；跳过 %d 段未匹配语音；重新载图后生效",
				result.Clips, result.Mode, result.Skipped), result.Clips, result.Clips)
		}
	case "voice-adopt":
		s.updateJob(id, "正在验证旧版/手工安装的游戏语音并登记文件哈希…", 0, 1)
		s.mu.Lock()
		config := *s.config
		s.mu.Unlock()
		var clips int
		clips, err = config.AdoptVoicePack(req.Path, parser.PlaybackMode(req.Mode))
		if err == nil {
			s.updateJob(id, fmt.Sprintf("已纳入管理 %d 段游戏语音；现在可安全卸载此模式", clips), 1, 1)
		}
	case "voice-uninstall":
		s.updateJob(id, "正在核验游戏语音文件和安装清单…", 0, 1)
		s.mu.Lock()
		config := *s.config
		s.mu.Unlock()
		err = config.UninstallVoicePack(req.Path, parser.PlaybackMode(req.Mode))
		if err == nil {
			s.updateJob(id, "游戏语音预设已安全卸载，原始 WAV/REC 未修改", 1, 1)
		}
	case "replay-adopt":
		s.updateJob(id, "正在校验已有回放并登记文件哈希…", 0, 1)
		s.mu.Lock()
		err = s.config.AdoptReplay(req.Path, s.configPath)
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "已纳入管理。现在可单独卸载此模式。", 1, 1)
		}
	case "replay-uninstall":
		s.updateJob(id, "正在验证回放文件哈希…", 0, 1)
		s.mu.Lock()
		err = s.config.UninstallReplay(req.Path, s.configPath)
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "已从 bot_replay 卸载此模式的回放", 1, 1)
		}
	case "legacy-uninstall":
		s.updateJob(id, "正在卸载旧版 .dem 复制记录…", 0, 1)
		s.mu.Lock()
		err = s.config.UninstallDemo(req.Path, s.configPath)
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "旧版 .dem 已安全卸载", 1, 1)
		}
	case "import":
		s.updateJob(id, "正在复制游戏 Demo 到素材库…", 0, 1)
		s.mu.Lock()
		var output string
		output, err = s.config.ImportGameDemo(req.Path)
		if err == nil {
			err = s.config.Save(s.configPath)
		}
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "已保存到素材库："+output, 1, 1)
		}
	case "batch-scan":
		err = s.batchProbe(id, req.Scope)
	}
}

func (s *Service) batchProbe(id, scope string) error {
	s.mu.Lock()
	var items []demomanager.DemoItem
	var err error
	if scope == "library" {
		items, err = s.config.LibraryDemos()
	} else {
		items, err = s.config.GameDemos()
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	var pending []demomanager.DemoItem
	for _, item := range items {
		if s.config.ScanStatus(item.Path, item.Info) == "未检查" {
			pending = append(pending, item)
		}
	}
	s.mu.Unlock()
	if len(pending) == 0 {
		s.updateJob(id, "所有文件都已有当前版本的语音扫描结果", 1, 1)
		return nil
	}
	failed, withVoice := 0, 0
	for i, item := range pending {
		s.updateJob(id, fmt.Sprintf("扫描 %d/%d · %s", i+1, len(pending), item.Relative), i, len(pending))
		s.mu.Lock()
		result, scanErr := s.config.ScanVoice(item.Path)
		saveErr := s.config.Save(s.configPath)
		s.mu.Unlock()
		if saveErr != nil {
			return fmt.Errorf("保存批量扫描缓存: %w", saveErr)
		}
		if scanErr != nil {
			failed++
		}
		if result.Packets > 0 {
			withVoice++
		}
	}
	s.updateJob(id,
		fmt.Sprintf("已检查 %d 个 Demo；%d 个有语音，%d 个失败", len(pending), withVoice, failed),
		len(pending), len(pending))
	if failed != 0 {
		// Do not silently classify failed scans as voice-free; per-file cache
		// holds the precise failure marker for the UI.
		return fmt.Errorf("%d 个 Demo 扫描失败，详情见列表中的“检查失败”状态", failed)
	}
	return nil
}

// Used by the GUI to display a friendly short status without exposing a
// potentially huge parser stack or filenames to other devices.
func operationLabel(op string) string {
	switch strings.TrimSpace(op) {
	case "scan":
		return "语音检测"
	case "analyze":
		return "解析 Demo"
	case "voice-decode":
		return "仅解码 Demo 语音"
	case "entity-audit":
		return "核验 Demo 武器实体转移"
	case "voice-install":
		return "安装游戏语音"
	case "voice-adopt":
		return "纳入管理已有游戏语音"
	case "voice-uninstall":
		return "卸载游戏语音"
	case "replay-install":
		return "安装 Bot Replay 回放"
	case "replay-adopt":
		return "管理已存在的回放"
	case "replay-uninstall":
		return "卸载 Bot Replay 回放"
	case "legacy-uninstall":
		return "卸载旧版 .dem"
	case "import":
		return "保存游戏 Demo"
	case "batch-scan":
		return "批量检测"
	default:
		return op
	}
}
