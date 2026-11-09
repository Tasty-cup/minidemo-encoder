package gui

import (
	"fmt"
	"net/http"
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
	case "scan", "analyze", "install", "uninstall", "import", "batch-scan":
	default:
		writeError(w, http.StatusBadRequest, "未知操作")
		return
	}
	if req.Scope != "library" && req.Scope != "game" {
		writeError(w, http.StatusBadRequest, "请选择素材库或游戏 Demo")
		return
	}
	if req.Operation == "install" && req.Scope != "library" ||
		req.Operation == "uninstall" && req.Scope != "game" ||
		req.Operation == "import" && req.Scope != "game" {
		writeError(w, http.StatusBadRequest, "该操作不支持此来源")
		return
	}
	// Resolve the path from a fresh validated directory listing. The web
	// page cannot use arbitrary file system paths as action arguments.
	s.mu.Lock()
	if req.Operation != "batch-scan" {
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
	case "install":
		s.updateJob(id, "正在复制 Demo 到游戏目录…", 0, 1)
		s.mu.Lock()
		var output string
		output, err = s.config.InstallDemo(req.Path, s.configPath)
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "安装成功："+output, 1, 1)
		}
	case "uninstall":
		s.updateJob(id, "正在验证文件哈希并安全卸载…", 0, 1)
		s.mu.Lock()
		err = s.config.UninstallDemo(req.Path, s.configPath)
		s.mu.Unlock()
		if err == nil {
			s.updateJob(id, "已卸载（素材库源文件保留）", 1, 1)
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
	case "install":
		return "安装 Demo"
	case "uninstall":
		return "卸载 Demo"
	case "import":
		return "保存游戏 Demo"
	case "batch-scan":
		return "批量检测"
	default:
		return op
	}
}
