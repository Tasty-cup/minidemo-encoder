package gui

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/parser"
)

//go:embed assets/index.html assets/app.css assets/app.js assets/icon.svg assets/favicon.ico
var assets embed.FS

type Service struct {
	mu             sync.Mutex
	config         *demomanager.Config
	configPath     string
	explorerOpener func(string, bool) error
	token          string
	expectedHost   string
	jobsMu         sync.Mutex
	job            *Job
	lastActivity   atomic.Int64
}

type Job struct {
	ID        string `json:"id"`
	Operation string `json:"operation"`
	State     string `json:"state"`
	Message   string `json:"message"`
	Current   int    `json:"current"`
	Total     int    `json:"total"`
	Error     string `json:"error,omitempty"`
	Started   string `json:"started"`
	Finished  string `json:"finished,omitempty"`
}

type configView struct {
	GameDir        string `json:"game_dir"`
	LibraryDir     string `json:"library_dir"`
	OutputDir      string `json:"output_dir"`
	ReplayMode     string `json:"replay_mode"`
	VoiceMode      string `json:"voice_mode"`
	VoiceExtractor string `json:"voice_extractor"`
}

type demoRow struct {
	Path         string `json:"path"`
	Name         string `json:"name"`
	Relative     string `json:"relative"`
	Size         int64  `json:"size"`
	Modified     string `json:"modified"`
	VoiceStatus  string `json:"voice_status"`
	VoicePackets int    `json:"voice_packets"`
	VoiceError   string `json:"voice_error,omitempty"`
	ScannedMap   string `json:"scanned_map,omitempty"`
	Installed    bool   `json:"installed"`
	ExportStatus string `json:"export_status,omitempty"`
	ExportWAV    int    `json:"export_wav"`
}

type jobRequest struct {
	Operation string `json:"operation"`
	Scope     string `json:"scope"`
	Path      string `json:"path"`
	Mode      string `json:"mode,omitempty"`
}

type settingsRequest struct {
	GameDir        string `json:"game_dir"`
	LibraryDir     string `json:"library_dir"`
	OutputDir      string `json:"output_dir"`
	ReplayMode     string `json:"replay_mode"`
	VoiceMode      string `json:"voice_mode"`
	VoiceExtractor string `json:"voice_extractor"`
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func NewService(c *demomanager.Config, configPath string) (*Service, error) {
	if c == nil || strings.TrimSpace(configPath) == "" {
		return nil, errors.New("missing config or settings file")
	}
	token, err := randomSecret()
	if err != nil {
		return nil, err
	}
	s := &Service{config: c, configPath: configPath, token: token, explorerOpener: openExplorer}
	s.touch()
	return s, nil
}

func (s *Service) SetExpectedHost(host string) { s.expectedHost = host }
func (s *Service) touch()                      { s.lastActivity.Store(time.Now().UnixNano()) }
func (s *Service) IdleFor() time.Duration {
	return time.Since(time.Unix(0, s.lastActivity.Load()))
}
func (s *Service) Busy() bool {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	return s.job != nil && s.job.State == "running"
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.page)
	mux.HandleFunc("/assets/app.css", s.static("assets/app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/assets/app.js", s.static("assets/app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("/assets/icon.svg", s.static("assets/icon.svg", "image/svg+xml"))
	mux.HandleFunc("/favicon.ico", s.static("assets/favicon.ico", "image/x-icon"))
	mux.HandleFunc("/api/state", s.api(s.state))
	mux.HandleFunc("/api/demos", s.api(s.demos))
	mux.HandleFunc("/api/exports", s.api(s.exports))
	mux.HandleFunc("/api/installed", s.api(s.installed))
	mux.HandleFunc("/api/replay-plan", s.api(s.replayPlan))
	mux.HandleFunc("/api/rec-protection", s.api(s.recProtection))
	mux.HandleFunc("/api/settings", s.api(s.settings))
	mux.HandleFunc("/api/pick-folder", s.api(s.pickFolder))
	mux.HandleFunc("/api/pick-decoder", s.api(s.pickDecoder))
	mux.HandleFunc("/api/explorer", s.api(s.revealInExplorer))
	mux.HandleFunc("/api/jobs", s.api(s.jobs))
	mux.HandleFunc("/api/job", s.api(s.jobStatus))
	mux.HandleFunc("/api/heartbeat", s.api(s.heartbeat))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if s.expectedHost != "" && r.Host != s.expectedHost {
			writeError(w, http.StatusForbidden, "invalid host")
			return
		}
		s.touch()
		mux.ServeHTTP(w, r)
	})
}

func (s *Service) static(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		data, err := assets.ReadFile(name)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "embedded asset unavailable")
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}

func (s *Service) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	b, err := assets.ReadFile("assets/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "embedded UI missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(strings.ReplaceAll(string(b), "{{TOKEN}}", html.EscapeString(s.token))))
}

func (s *Service) api(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A random per-process header prevents a web page elsewhere from
		// silently invoking local file operations through CSRF.
		if r.Header.Get("X-Demo-Token") != s.token {
			writeError(w, http.StatusForbidden, "missing or invalid local session token")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			writeError(w, http.StatusForbidden, "cross-origin request denied")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		writeError(w, http.StatusMethodNotAllowed, method+" required")
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid request: %w", err)
	}
	var extra interface{}
	if err := dec.Decode(&extra); err == nil {
		return errors.New("unexpected additional JSON")
	} else if !errors.Is(err, io.EOF) {
		return fmt.Errorf("invalid JSON suffix: %w", err)
	}
	return nil
}

func view(c *demomanager.Config) configView {
	return configView{
		GameDir: c.GameDir, LibraryDir: c.LibraryDir, OutputDir: c.OutputDir,
		ReplayMode: string(c.ReplayMode), VoiceMode: string(c.VoiceMode),
		VoiceExtractor: c.VoiceExtractor,
	}
}

func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	s.mu.Lock()
	conf := view(s.config)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":   conf,
		"platform": runtime.GOOS,
		"version":  "GUI 1.0",
	})
}

func matchingRow(c *demomanager.Config, item demomanager.DemoItem, exported []demomanager.VoiceOutput) demoRow {
	r := demoRow{
		Path: item.Path, Name: filepath.Base(item.Path), Relative: item.Relative,
		Size: item.Size, Modified: item.Modified.Format("2006-01-02 15:04"),
		VoiceStatus: c.ScanStatus(item.Path, item.Info),
	}
	if scan, ok := c.VoiceScans[demomanager.PathKey(item.Path)]; ok &&
		scan.Size == item.Size && scan.ModifiedNS == item.Modified.UnixNano() {
		r.VoicePackets, r.VoiceError, r.ScannedMap = scan.Packets, scan.Error, scan.Map
	}
	_, r.Installed = c.Installs[demomanager.PathKey(item.Path)]
	for _, v := range demomanager.FindExportedVoice(exported, item) {
		r.ExportStatus = "存在同名导出 (" + v.Map + ")"
		r.ExportWAV += len(v.Files)
	}
	return r
}

func (s *Service) demos(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	scope := r.URL.Query().Get("scope")
	if scope != "library" && scope != "game" {
		writeError(w, http.StatusBadRequest, "scope must be library or game")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root := s.config.LibraryDir
	if scope == "game" {
		root = s.config.GameDir
	}
	if root == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"items": []demoRow{}, "configured": false})
		return
	}
	var items []demomanager.DemoItem
	var err error
	if scope == "game" {
		items, err = s.config.GameDemos()
	} else {
		items, err = s.config.LibraryDemos()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	exported, _ := s.config.ExportedVoices()
	rows := make([]demoRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, matchingRow(s.config, item, exported))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": rows, "configured": true})
}

func (s *Service) exports(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	s.mu.Lock()
	outputs, err := s.config.ExportedVoices()
	s.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if outputs == nil {
		outputs = []demomanager.VoiceOutput{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": outputs})
}

func (s *Service) settings(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if s.Busy() {
		writeError(w, http.StatusConflict, "有任务正在执行，请任务完成后更改目录")
		return
	}
	var req settingsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := *s.config
	next.GameDir = ""
	next.LibraryDir = ""
	if strings.TrimSpace(req.GameDir) != "" {
		if err := next.SetGameDir(req.GameDir); err != nil {
			writeError(w, http.StatusBadRequest, "游戏目录: "+err.Error())
			return
		}
	}
	if strings.TrimSpace(req.LibraryDir) != "" {
		if err := next.SetLibraryDir(req.LibraryDir); err != nil {
			writeError(w, http.StatusBadRequest, "素材目录: "+err.Error())
			return
		}
	}
	if req.ReplayMode != "all" && req.ReplayMode != "pregame" && req.ReplayMode != "full" {
		writeError(w, http.StatusBadRequest, "无效回放模式")
		return
	}
	switch req.VoiceMode {
	case "off", "index", "split-full", "single-full":
	default:
		writeError(w, http.StatusBadRequest, "无效语音模式")
		return
	}
	if strings.TrimSpace(req.OutputDir) == "" {
		writeError(w, http.StatusBadRequest, "请设置解析输出目录")
		return
	}
	absOutput, err := filepath.Abs(strings.Trim(req.OutputDir, "\""))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	next.OutputDir = filepath.Clean(absOutput)
	next.ReplayMode = parser.PlaybackMode(req.ReplayMode)
	next.VoiceMode = parser.VoiceMode(req.VoiceMode)
	next.VoiceExtractor = strings.TrimSpace(req.VoiceExtractor)
	if err := next.Save(s.configPath); err != nil {
		writeError(w, http.StatusInternalServerError, "设置未保存: "+err.Error())
		return
	}
	*s.config = next
	writeJSON(w, http.StatusOK, map[string]interface{}{"config": view(s.config), "message": "设置已保存"})
}

func (s *Service) pickFolder(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Initial string `json:"initial"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	path, err := chooseFolder(req.Initial)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (s *Service) heartbeat(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Service) chosenItem(scope, path string) (demomanager.DemoItem, error) {
	if path == "" {
		return demomanager.DemoItem{}, errors.New("没有选择 Demo")
	}
	var rows []demomanager.DemoItem
	var err error
	switch scope {
	case "library":
		rows, err = s.config.LibraryDemos()
	case "game":
		rows, err = s.config.GameDemos()
	default:
		return demomanager.DemoItem{}, errors.New("无效 Demo 来源")
	}
	if err != nil {
		return demomanager.DemoItem{}, err
	}
	if linfo, lerr := os.Lstat(path); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
		return demomanager.DemoItem{}, errors.New("Demo 不在当前配置的目录内，或不是常规文件")
	}
	wantKey := demomanager.PathKey(path)
	for _, item := range rows {
		if demomanager.PathKey(item.Path) == wantKey {
			info, err := os.Lstat(item.Path)
			if err != nil {
				return demomanager.DemoItem{}, err
			}
			if info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
				return item, nil
			}
		}
	}
	return demomanager.DemoItem{}, errors.New("Demo 不在当前配置的目录内，或不是常规文件")
}
