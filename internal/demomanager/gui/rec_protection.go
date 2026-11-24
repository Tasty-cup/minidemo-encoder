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

type recProtectionRequest struct {
	Scope    string `json:"scope"` // parsed, installed, all-parsed
	Path     string `json:"path"`
	Mode     string `json:"mode"` // full, pregame, all
	ReadOnly bool   `json:"read_only"`
}

type recProtectionGroup struct {
	Mode      string `json:"mode"`
	Directory string `json:"directory"`
	Exists    bool   `json:"exists"`
	Total     int    `json:"total"`
	ReadOnly  int    `json:"read_only"`
}

func (s *Service) recProtection(w http.ResponseWriter, r *http.Request) {
	var req recProtectionRequest
	switch r.Method {
	case http.MethodGet:
		req.Scope = r.URL.Query().Get("scope")
		req.Path = r.URL.Query().Get("path")
		req.Mode = r.URL.Query().Get("mode")
	case http.MethodPost:
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	default:
		writeError(w, http.StatusMethodNotAllowed, "GET or POST required")
		return
	}
	if req.Scope == "parsed" && req.Mode == "" {
		req.Mode = "all"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPost && s.Busy() {
		writeError(w, http.StatusConflict, "请在正在运行的解析/安装任务完成后再修改 REC 属性")
		return
	}
	groups, err := s.recProtectionTargets(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.Method == http.MethodGet {
		for i := range groups {
			if !groups[i].Exists {
				continue
			}
			stat, err := demomanager.InspectRecFiles(groups[i].Directory)
			if err != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("%s REC 状态检查失败：%v", groups[i].Mode, err))
				return
			}
			groups[i].Total, groups[i].ReadOnly = stat.Total, stat.ReadOnly
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"groups": groups})
		return
	}
	var roots []string
	for _, group := range groups {
		if group.Exists {
			roots = append(roots, group.Directory)
		}
	}
	stat, changed, err := demomanager.SetRecFilesReadOnly(roots, req.ReadOnly)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "total": stat.Total, "read_only": stat.ReadOnly,
		"changed": changed, "scope": req.Scope,
	})
}

// recProtectionTargets accepts only output paths derived from an indexed Demo
// or exact directories returned by the current game replay listing.
func (s *Service) recProtectionTargets(req recProtectionRequest) ([]recProtectionGroup, error) {
	switch req.Scope {
	case "parsed":
		mode := parser.PlaybackMode(req.Mode)
		var modes []parser.PlaybackMode
		switch mode {
		case parser.ModeFull, parser.ModePreGame:
			modes = []parser.PlaybackMode{mode}
		case parser.ModeAll:
			modes = []parser.PlaybackMode{parser.ModePreGame, parser.ModeFull}
		default:
			return nil, errors.New("请选择 full、pregame 或 all")
		}
		if req.Path == "" {
			return nil, errors.New("请在 Demo 素材库中选择录像")
		}
		item, err := s.chosenItem("library", req.Path)
		if err != nil {
			return nil, err
		}
		mapName, demoName, err := parser.ReplayOutputIdentity(item.Path)
		if err != nil {
			return nil, err
		}
		if s.config.OutputDir == "" {
			return nil, errors.New("未设置解析输出目录")
		}
		groups := make([]recProtectionGroup, 0, len(modes))
		for _, m := range modes {
			target := filepath.Join(s.config.OutputDir, string(m), mapName, demoName)
			exists, err := verifiedRecTarget(s.config.OutputDir, target)
			if err != nil {
				return nil, err
			}
			groups = append(groups, recProtectionGroup{Mode: string(m), Directory: target, Exists: exists})
		}
		return groups, nil
	case "installed":
		if req.Path == "" || req.Mode != "" {
			return nil, errors.New("请选择已安装的回放目录")
		}
		root, err := demomanager.ReplayDataRoot(s.config.GameDir)
		if err != nil {
			return nil, err
		}
		existing, err := s.config.ExistingReplays()
		if err != nil {
			return nil, err
		}
		for _, item := range existing {
			if demomanager.PathKey(item.Destination) != demomanager.PathKey(req.Path) {
				continue
			}
			exists, err := verifiedRecTarget(root, item.Destination)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, errors.New("回放目录已不存在")
			}
			return []recProtectionGroup{{Mode: string(item.Mode), Directory: item.Destination, Exists: true}}, nil
		}
		return nil, errors.New("只允许修改当前游戏中已索引回放的 REC 属性")
	case "all-parsed":
		if req.Path != "" || req.Mode != "" {
			return nil, errors.New("全部解析结果操作不接受自定义目录或模式")
		}
		return s.allParsedRecTargets()
	default:
		return nil, errors.New("不支持的 REC 属性操作")
	}
}

func verifiedRecTarget(root, target string) (bool, error) {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, fmt.Errorf("解析目录不可访问：%w", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, errors.New("REC 路径超出设定的根目录")
	}
	// Refuse links/junctions at any level, including a link to a different
	// preset inside the same root. Resolve the target as a second containment
	// check for Windows junctions.
	cursor := root
	for _, segment := range strings.Split(rel, string(filepath.Separator)) {
		cursor = filepath.Join(cursor, segment)
		info, err := os.Lstat(cursor)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("REC 目录包含文件或链接：%s", cursor)
		}
	}
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return false, err
	}
	inside, err := filepath.Rel(base, real)
	if err != nil || filepath.IsAbs(inside) || inside == ".." ||
		strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return false, errors.New("REC 路径解析后越过了工作目录")
	}
	return true, nil
}

// Global batch protection only visits the known parser layout:
// output/{full,pregame}/{map}/{demo}/roundN/{CT,T}/*.rec.
func (s *Service) allParsedRecTargets() ([]recProtectionGroup, error) {
	root := s.config.OutputDir
	if root == "" {
		return nil, errors.New("未设置解析输出目录")
	}
	if _, err := filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	var groups []recProtectionGroup
	for _, mode := range []string{"full", "pregame"} {
		level := filepath.Join(root, mode)
		exists, err := verifiedRecTarget(root, level)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		maps, err := os.ReadDir(level)
		if err != nil {
			return nil, err
		}
		for _, m := range maps {
			if !m.IsDir() || strings.HasPrefix(m.Name(), ".") {
				continue
			}
			mapFolder := filepath.Join(level, m.Name())
			if _, err := verifiedRecTarget(root, mapFolder); err != nil {
				return nil, err
			}
			demos, err := os.ReadDir(mapFolder)
			if err != nil {
				return nil, err
			}
			for _, demo := range demos {
				if !demo.IsDir() || strings.HasPrefix(demo.Name(), ".") {
					continue
				}
				dest := filepath.Join(mapFolder, demo.Name())
				ok, err := verifiedRecTarget(root, dest)
				if err != nil {
					return nil, err
				}
				if ok {
					groups = append(groups, recProtectionGroup{Mode: mode, Directory: dest, Exists: true})
				}
				if len(groups) > 5000 {
					return nil, errors.New("解析结果目录超过 5000 个，已停止批量操作")
				}
			}
		}
	}
	return groups, nil
}
