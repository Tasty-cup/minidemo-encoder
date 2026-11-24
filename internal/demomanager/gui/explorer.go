package gui

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// explorerRequest is deliberately an intent, not an arbitrary OS path.
// Resolve every target through saved configuration or a validated listing.
type explorerRequest struct {
	Kind  string `json:"kind"` // game, library, output, demo, replay, voice, legacy, parsed
	Scope string `json:"scope,omitempty"`
	Path  string `json:"path,omitempty"`
	Mode  string `json:"mode,omitempty"`
}

func (s *Service) revealInExplorer(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req explorerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Hold config lock only while validating. Explorer can take time to launch.
	s.mu.Lock()
	target, selectFile, err := s.explorerTarget(req)
	s.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.explorerOpener(target, selectFile); err != nil {
		writeError(w, http.StatusInternalServerError, "无法启动 Windows 资源管理器："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// explorerTarget is also tested without ever starting Explorer.
func (s *Service) explorerTarget(req explorerRequest) (string, bool, error) {
	c := s.config
	if c == nil {
		return "", false, errors.New("未载入目录配置")
	}
	// No path overrides for saved root shortcuts.
	var root, target string
	selectFile := false
	switch req.Kind {
	case "game", "library", "output":
		if req.Path != "" || req.Scope != "" || req.Mode != "" {
			return "", false, errors.New("目录快捷入口不接受任意路径")
		}
		switch req.Kind {
		case "game":
			root = c.GameDir
		case "library":
			root = c.LibraryDir
		case "output":
			root = c.OutputDir
		}
		target = root
	case "demo":
		if req.Mode != "" {
			return "", false, errors.New("不支持的定位模式")
		}
		item, err := s.chosenItem(req.Scope, req.Path)
		if err != nil {
			return "", false, err
		}
		switch req.Scope {
		case "library":
			root = c.LibraryDir
		case "game":
			root = c.GameDir
		default:
			return "", false, errors.New("无效 Demo 来源")
		}
		target = item.Path
		selectFile = true
	case "replay":
		if req.Scope != "" || req.Mode != "" {
			return "", false, errors.New("不支持的回放定位参数")
		}
		root = c.GameDir
		existing, err := c.ExistingReplays()
		if err != nil {
			return "", false, err
		}
		for _, item := range existing {
			if demomanager.PathKey(item.Destination) == demomanager.PathKey(req.Path) {
				target = item.Destination
				break
			}
		}
	case "voice":
		if req.Scope != "" || req.Mode != "" {
			return "", false, errors.New("不支持的语音定位参数")
		}
		root = c.OutputDir
		outputs, err := c.ExportedVoices()
		if err != nil {
			return "", false, err
		}
		for _, voice := range outputs {
			if demomanager.PathKey(voice.Dir) == demomanager.PathKey(req.Path) {
				target = voice.Dir
				break
			}
		}
	case "legacy":
		if req.Scope != "" || req.Mode != "" {
			return "", false, errors.New("不支持的旧版定位参数")
		}
		root = c.GameDir
		for _, rec := range c.ManagedInstalls() {
			if demomanager.PathKey(rec.Destination) == demomanager.PathKey(req.Path) &&
				demomanager.PathKey(rec.GameRoot) == demomanager.PathKey(c.GameDir) {
				target = rec.Destination
				selectFile = true
				break
			}
		}
	case "parsed":
		if req.Scope != "library" || (req.Mode != string(parser.ModeFull) && req.Mode != string(parser.ModePreGame)) {
			return "", false, errors.New("请选择素材库中的 full 或 pregame")
		}
		item, err := s.chosenItem(req.Scope, req.Path)
		if err != nil {
			return "", false, err
		}
		mapName, demoName, err := parser.ReplayOutputIdentity(item.Path)
		if err != nil {
			return "", false, err
		}
		root = c.OutputDir
		target = filepath.Join(root, req.Mode, mapName, demoName)
	default:
		return "", false, errors.New("不支持的资源管理器操作")
	}
	if target == "" {
		return "", false, errors.New("目录尚未配置，或者选中的文件已不在索引中")
	}
	// Config paths and the entries returned by the index may contain junctions
	// or symlinks. Resolve them and refuse to leave the configured root.
	resolved, err := checkedExplorerPath(root, target, selectFile)
	if err != nil {
		return "", false, err
	}
	return resolved, selectFile, nil
}

func checkedExplorerPath(root, target string, selectFile bool) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("请先保存对应的目录设置")
	}
	if strings.TrimSpace(target) == "" {
		return "", errors.New("没有可定位的路径")
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("工作目录不可访问：%w", err)
	}
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("文件或目录已移动，或者不存在：%w", err)
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return "", err
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("请求的路径不属于当前工作目录")
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if selectFile && !info.Mode().IsRegular() {
		return "", errors.New("要定位的 Demo 文件不是常规文件")
	}
	if !selectFile && !info.IsDir() {
		return "", errors.New("要打开的位置不是文件夹")
	}
	return real, nil
}
