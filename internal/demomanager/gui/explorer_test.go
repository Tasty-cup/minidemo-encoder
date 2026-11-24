package gui

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func TestExplorerTargetsAreKnownAndInsideConfiguredRoots(t *testing.T) {
	s, _, source, game := guiFixture(t)
	root := s.config.OutputDir
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	gameDemo := filepath.Join(game, "existing.dem")
	if err := os.WriteFile(gameDemo, []byte("HL2DEMO\x00test"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		req        explorerRequest
		target     string
		selectFile bool
	}{
		{explorerRequest{Kind: "game"}, game, false},
		{explorerRequest{Kind: "library"}, s.config.LibraryDir, false},
		{explorerRequest{Kind: "output"}, root, false},
		{explorerRequest{Kind: "demo", Scope: "library", Path: source}, source, true},
		{explorerRequest{Kind: "demo", Scope: "game", Path: gameDemo}, gameDemo, true},
	} {
		actual, selected, err := s.explorerTarget(test.req)
		if err != nil || demomanager.PathKey(actual) != demomanager.PathKey(test.target) || selected != test.selectFile {
			t.Fatalf("target %+v: got %q selected=%t error=%v", test.req, actual, selected, err)
		}
	}

	outside := filepath.Join(t.TempDir(), "private.dem")
	if err := os.WriteFile(outside, []byte("private"), 0644); err != nil {
		t.Fatal(err)
	}
	cases := []explorerRequest{
		{Kind: "game", Path: outside},
		{Kind: "library", Scope: "game"},
		{Kind: "output", Mode: "full"},
		{Kind: "demo", Scope: "library", Path: outside},
		{Kind: "demo", Scope: "game", Path: outside},
		{Kind: "demo", Scope: "installed", Path: source},
		{Kind: "demo", Scope: "library", Path: filepath.Join(s.config.LibraryDir, "..", "outside.dem")},
		{Kind: "replay", Path: game},
		{Kind: "voice", Path: outside},
		{Kind: "legacy", Path: gameDemo},
		{Kind: "parsed", Scope: "game", Mode: "full", Path: gameDemo},
		{Kind: "parsed", Scope: "library", Mode: "unknown", Path: source},
		{Kind: "unknown", Path: source},
	}
	for _, req := range cases {
		if path, _, err := s.explorerTarget(req); err == nil {
			t.Errorf("unauthorized Explorer target accepted %+v -> %s", req, path)
		}
	}
}

func TestExplorerValidatesReplayVoiceLegacyAndParsed(t *testing.T) {
	s, source, root := func() (*Service, string, string) {
		service, file, data := prepareGuiReplayFixture(t, parser.ModeFull)
		return service, file, data
	}()
	output := s.config.OutputDir
	demo := source
	// The existing preset is visible independently of management status.
	preset := filepath.Join(root, "full", "de_inferno", "existing")
	if err := os.MkdirAll(preset, 0755); err != nil {
		t.Fatal(err)
	}
	if got, selected, err := s.explorerTarget(explorerRequest{Kind: "replay", Path: preset}); err != nil || selected || got != preset {
		t.Fatalf("failed to open visible replay directory: %q %t %v", got, selected, err)
	}
	if _, _, err := s.explorerTarget(explorerRequest{Kind: "replay", Path: filepath.Dir(preset)}); err == nil {
		t.Fatal("parent map folder must not be accepted as an indexed preset")
	}

	voice := filepath.Join(output, "voice", "de_inferno", "fixture")
	if err := os.MkdirAll(voice, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(voice, "voice.json"), []byte(`{"demo":"fixture","map":"de_inferno","packet_count":2,"status":"indexed","turns":[],"audio_files":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if got, selected, err := s.explorerTarget(explorerRequest{Kind: "voice", Path: voice}); err != nil || selected || got != voice {
		t.Fatalf("failed to open indexed voice output: %q %t %v", got, selected, err)
	}

	parsed := filepath.Join(output, "full", "de_inferno", "fixture")
	if got, selected, err := s.explorerTarget(explorerRequest{Kind: "parsed", Scope: "library", Path: demo, Mode: "full"}); err != nil || selected || got != parsed {
		t.Fatalf("failed to open parser output: %q %t %v", got, selected, err)
	}
	if _, _, err := s.explorerTarget(explorerRequest{Kind: "parsed", Scope: "library", Path: demo, Mode: "pregame"}); err == nil {
		t.Fatal("missing parsed output should be rejected")
	}

	legacy, err := s.config.InstallDemo(demo, s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, selected, err := s.explorerTarget(explorerRequest{Kind: "legacy", Path: legacy}); err != nil || !selected || got != legacy {
		t.Fatalf("legacy Demo cannot be selected: %q %t %v", got, selected, err)
	}
}

func TestExplorerPreventsSymlinkEscapeAndMissingPaths(t *testing.T) {
	root := t.TempDir()
	inner := filepath.Join(root, "inside")
	outside := t.TempDir()
	if err := os.MkdirAll(inner, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := checkedExplorerPath(root, inner, false); err != nil {
		t.Fatal(err)
	}
	if _, err := checkedExplorerPath(root, outside, false); err == nil {
		t.Fatal("outside root accepted")
	}
	file := filepath.Join(inner, "record.dem")
	if err := os.WriteFile(file, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := checkedExplorerPath(root, file, false); err == nil {
		t.Fatal("file treated as directory")
	}
	if _, err := checkedExplorerPath(root, inner, true); err == nil {
		t.Fatal("directory treated as file")
	}
	if _, err := checkedExplorerPath(root, filepath.Join(inner, "missing"), false); err == nil {
		t.Fatal("missing directory accepted")
	}
	link := filepath.Join(inner, "outside-link")
	if err := os.Symlink(outside, link); err == nil {
		if _, err := checkedExplorerPath(root, link, false); err == nil {
			t.Fatal("symlink escape was allowed")
		}
	}
}

func TestExplorerAPIAuthenticatesAndPassesOnlyValidatedPath(t *testing.T) {
	s, _, source, _ := guiFixture(t)
	called := 0
	var opened string
	var selected bool
	s.explorerOpener = func(path string, selection bool) error {
		called++
		opened, selected = path, selection
		return nil
	}
	unauth := request(s, http.MethodPost, "/api/explorer", explorerRequest{Kind: "library"}, "", "")
	if unauth.Code != http.StatusForbidden {
		t.Fatalf("missing token returned %d", unauth.Code)
	}
	crossOrigin := request(s, http.MethodPost, "/api/explorer", explorerRequest{Kind: "library"}, s.token, "https://example.test")
	if crossOrigin.Code != http.StatusForbidden {
		t.Fatal("cross-origin Explorer launch was allowed")
	}
	notPost := request(s, http.MethodGet, "/api/explorer", nil, s.token, "")
	if notPost.Code != http.StatusMethodNotAllowed {
		t.Fatal("GET unexpectedly launched Explorer")
	}
	untrusted := request(s, http.MethodPost, "/api/explorer", explorerRequest{Kind: "demo", Scope: "library", Path: filepath.Join(t.TempDir(), "other.dem")}, s.token, "")
	if untrusted.Code != http.StatusBadRequest {
		t.Fatal("unindexed path accepted")
	}
	if called != 0 {
		t.Fatal("untrusted request spawned Explorer")
	}
	ok := request(s, http.MethodPost, "/api/explorer", explorerRequest{Kind: "demo", Scope: "library", Path: source}, s.token, "")
	if ok.Code != http.StatusOK || called != 1 || opened != source || !selected {
		t.Fatalf("Explorer endpoint failed: %d %+v", ok.Code, decodeResponse(t, ok))
	}
	s.explorerOpener = func(string, bool) error { return errors.New("shell start failed") }
	failed := request(s, http.MethodPost, "/api/explorer", explorerRequest{Kind: "library"}, s.token, "")
	if failed.Code != http.StatusInternalServerError || !strings.Contains(failed.Body.String(), "shell start failed") {
		t.Fatal("Explorer process errors not surfaced")
	}
}
