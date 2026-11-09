package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
)

func guiFixture(t *testing.T) (*Service, string, string, string) {
	t.Helper()
	root := t.TempDir()
	game := filepath.Join(root, "Counter-Strike Global Offensive", "csgo")
	library := filepath.Join(root, "library")
	if err := os.MkdirAll(game, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(library, 0755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(library, "fixture.dem")
	if err := os.WriteFile(source, []byte("HL2DEMO\x00demo-data"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := demomanager.DefaultConfig(root)
	if err := cfg.SetGameDir(game); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetLibraryDir(library); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "settings", "manager.json")
	s, err := NewService(cfg, path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path, source, game
}

func request(s *Service, method, path string, body interface{}, token, origin string) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(data))
	if token != "" {
		req.Header.Set("X-Demo-Token", token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, req)
	return response
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var result map[string]interface{}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %s (%v)", response.Body.String(), err)
	}
	return result
}

func waitForJob(t *testing.T, s *Service, id string) Job {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		s.jobsMu.Lock()
		var current Job
		if s.job != nil {
			current = *s.job
		}
		s.jobsMu.Unlock()
		if current.ID == id && current.State != "running" {
			return current
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job did not terminate")
	return Job{}
}

func TestGuiEmbeddedPageAndSecurity(t *testing.T) {
	s, _, _, _ := guiFixture(t)
	page := request(s, http.MethodGet, "/", nil, "", "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Demo Studio") ||
		!strings.Contains(page.Body.String(), s.token) {
		t.Fatalf("GUI html missing or invalid: status=%d", page.Code)
	}
	if got := page.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
		t.Fatalf("security header missing: %s", got)
	}
	for _, asset := range []string{"/assets/app.css", "/assets/app.js"} {
		r := request(s, http.MethodGet, asset, nil, "", "")
		if r.Code != http.StatusOK || r.Body.Len() == 0 {
			t.Errorf("%s not embedded", asset)
		}
	}
	unauth := request(s, http.MethodGet, "/api/state", nil, "", "")
	if unauth.Code != http.StatusForbidden {
		t.Fatal("API accepted missing token")
	}
	foreign := request(s, http.MethodPost, "/api/settings", map[string]string{}, s.token, "https://evil.example")
	if foreign.Code != http.StatusForbidden {
		t.Fatal("API accepted foreign origin")
	}
	ok := request(s, http.MethodGet, "/api/state", nil, s.token, "")
	if ok.Code != http.StatusOK || decodeResponse(t, ok)["config"] == nil {
		t.Fatalf("authenticated API not accessible: %s", ok.Body.String())
	}
	s.SetExpectedHost("127.0.0.1:48392")
	badHost := request(s, http.MethodGet, "/api/state", nil, s.token, "")
	if badHost.Code != http.StatusForbidden {
		t.Fatal("Host-header guard disabled")
	}
}

func TestGuiSettingSaveAndDemoListing(t *testing.T) {
	s, path, source, game := guiFixture(t)
	cfg := s.config
	req := settingsRequest{
		GameDir: cfg.GameDir, LibraryDir: cfg.LibraryDir, OutputDir: cfg.OutputDir,
		ReplayMode: "full", VoiceMode: "index",
	}
	saved := request(s, http.MethodPost, "/api/settings", req, s.token, "")
	if saved.Code != http.StatusOK {
		t.Fatalf("settings rejected: %s", saved.Body.String())
	}
	loaded, err := demomanager.Load(path, t.TempDir())
	if err != nil || loaded.ReplayMode != "full" {
		t.Fatalf("settings not persisted: %+v %v", loaded, err)
	}

	list := request(s, http.MethodGet, "/api/demos?scope=library", nil, s.token, "")
	if list.Code != http.StatusOK {
		t.Fatal(list.Body.String())
	}
	items, ok := decodeResponse(t, list)["items"].([]interface{})
	if !ok || len(items) != 1 || items[0].(map[string]interface{})["path"] != source {
		t.Fatalf("library list wrong: %s", list.Body.String())
	}

	badScope := request(s, http.MethodGet, "/api/demos?scope=outside", nil, s.token, "")
	if badScope.Code != http.StatusBadRequest {
		t.Fatal("unvalidated scope")
	}
	badConfig := settingsRequest{
		GameDir: game, LibraryDir: game, OutputDir: cfg.OutputDir,
		ReplayMode: "full", VoiceMode: "index",
	}
	invalid := request(s, http.MethodPost, "/api/settings", badConfig, s.token, "")
	if invalid.Code != http.StatusBadRequest {
		t.Fatal("overlapping directories accepted")
	}
	after, _ := demomanager.Load(path, t.TempDir())
	if after.LibraryDir != loaded.LibraryDir {
		t.Fatal("failed settings changed persisted settings")
	}
}

func TestGuiInstallAndUninstallJob(t *testing.T) {
	s, _, source, game := guiFixture(t)
	outside := filepath.Join(t.TempDir(), "private.dem")
	_ = os.WriteFile(outside, []byte("data"), 0644)
	invalid := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "install", Scope: "library", Path: outside}, s.token, "")
	if invalid.Code != http.StatusBadRequest {
		t.Fatal("GUI accepted outside-source install")
	}
	invalidAction := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "uninstall", Scope: "library", Path: source}, s.token, "")
	if invalidAction.Code != http.StatusBadRequest {
		t.Fatal("GUI accepted uninstalls from library")
	}
	start := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "install", Scope: "library", Path: source}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatalf("install rejected: %s", start.Body.String())
	}
	id := decodeResponse(t, start)["id"].(string)
	job := waitForJob(t, s, id)
	if job.State != "done" {
		t.Fatalf("install error: %+v", job)
	}
	target := filepath.Join(game, "fixture.dem")
	if _, err := os.Stat(target); err != nil {
		t.Fatal("install missing")
	}

	// An unmanaged game demo must not be exposed as a destructive operation.
	untracked := filepath.Join(game, "unmanaged.dem")
	_ = os.WriteFile(untracked, []byte("do-not-delete"), 0644)
	unsafe := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "uninstall", Scope: "game", Path: untracked}, s.token, "")
	if unsafe.Code != http.StatusAccepted {
		t.Fatal("unexpected job validation failure")
	}
	unsafeJob := waitForJob(t, s, decodeResponse(t, unsafe)["id"].(string))
	if unsafeJob.State != "error" {
		t.Fatalf("unmanaged delete succeeded: %+v", unsafeJob)
	}
	if _, err := os.Stat(untracked); err != nil {
		t.Fatal("unmanaged file deleted")
	}

	uninstall := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "uninstall", Scope: "game", Path: target}, s.token, "")
	if uninstall.Code != http.StatusAccepted {
		t.Fatal(uninstall.Body.String())
	}
	job = waitForJob(t, s, decodeResponse(t, uninstall)["id"].(string))
	if job.State != "done" {
		t.Fatalf("uninstall error: %+v", job)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("installed file still exists")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("original source was deleted")
	}
}
