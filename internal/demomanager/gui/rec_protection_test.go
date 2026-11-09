package gui

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func TestRecProtectionAPISafelyProtectsParsedAndInstalledRecs(t *testing.T) {
	s, demo, root := prepareGuiReplayFixture(t, parser.ModeAll)
	full := filepath.Join(s.config.OutputDir, "full", "de_inferno", "fixture")
	pregame := filepath.Join(s.config.OutputDir, "pregame", "de_inferno", "fixture")
	t.Cleanup(func() {
		for _, path := range []string{full, pregame} {
			_ = os.Chmod(filepath.Join(path, "round1", "CT", "player.rec"), 0644)
		}
	})
	urlPath := "/api/rec-protection?scope=parsed&mode=all&path=" + url.QueryEscape(demo)
	initial := request(s, http.MethodGet, urlPath, nil, s.token, "")
	if initial.Code != http.StatusOK {
		t.Fatalf("could not inspect parsed REC: %s", initial.Body.String())
	}
	groups := decodeResponse(t, initial)["groups"].([]interface{})
	if len(groups) != 2 || groups[0].(map[string]interface{})["total"] != float64(1) {
		t.Fatalf("unexpected REC preview: %s", initial.Body.String())
	}
	unauth := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "parsed", Path: demo, Mode: "all", ReadOnly: true}, "", "")
	if unauth.Code != http.StatusForbidden {
		t.Fatal("REC attributes changed without session token")
	}
	outside := filepath.Join(t.TempDir(), "bad.dem")
	blocked := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "parsed", Path: outside, Mode: "all", ReadOnly: true}, s.token, "")
	if blocked.Code != http.StatusBadRequest {
		t.Fatal("REC API accepted an unindexed file")
	}
	set := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "parsed", Path: demo, Mode: "all", ReadOnly: true}, s.token, "")
	if set.Code != http.StatusOK {
		t.Fatalf("REC set failed: %s", set.Body.String())
	}
	if decodeResponse(t, set)["changed"] != float64(2) {
		t.Fatalf("wrong protected count: %s", set.Body.String())
	}
	for _, p := range []string{full, pregame} {
		info, err := os.Stat(filepath.Join(p, "round1", "CT", "player.rec"))
		if err != nil || info.Mode().Perm()&0222 != 0 {
			t.Fatalf("REC was not protected: %s %v", p, err)
		}
		meta, err := os.Stat(filepath.Join(p, "demo_info.json"))
		if err != nil || meta.Mode().Perm()&0200 == 0 {
			t.Fatal("JSON was made read-only")
		}
	}
	installs, err := s.config.InstallReplay(demo, parser.ModeFull, s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(root, "full", "de_inferno", "fixture")
	if installs[0].Destination != installed {
		t.Fatal("unexpected installed root")
	}
	getInstalled := "/api/rec-protection?scope=installed&path=" + url.QueryEscape(installed)
	if got := request(s, http.MethodGet, getInstalled, nil, s.token, ""); got.Code != http.StatusOK {
		t.Fatalf("cannot read installed REC state: %s", got.Body.String())
	}
	restore := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "installed", Path: installed, ReadOnly: false}, s.token, "")
	if restore.Code != http.StatusOK {
		t.Fatalf("cannot restore installed writable REC: %s", restore.Body.String())
	}
	installedRec := filepath.Join(installed, "round1", "CT", "player.rec")
	info, err := os.Stat(installedRec)
	if err != nil || info.Mode().Perm()&0200 == 0 {
		t.Fatal("installed REC is still protected")
	}
	invalidInstalled := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "installed", Path: filepath.Dir(installed), ReadOnly: true}, s.token, "")
	if invalidInstalled.Code != http.StatusBadRequest {
		t.Fatal("unindexed parent folder was treated as an installed preset")
	}
	unprotect := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "parsed", Path: demo, Mode: "all", ReadOnly: false}, s.token, "")
	if unprotect.Code != http.StatusOK {
		t.Fatalf("restore parsed REC failed: %s", unprotect.Body.String())
	}
}

func TestGlobalRecProtectionChangesOnlyKnownParserOutputs(t *testing.T) {
	s, demo, _ := prepareGuiReplayFixture(t, parser.ModeAll)
	_ = demo
	rec := filepath.Join(s.config.OutputDir, "full", "de_inferno", "fixture", "round1", "CT", "player.rec")
	t.Cleanup(func() { _ = os.Chmod(rec, 0644) })
	invalid := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "all-parsed", Path: s.config.OutputDir, ReadOnly: true}, s.token, "")
	if invalid.Code != http.StatusBadRequest {
		t.Fatal("global protection accepted an arbitrary path")
	}
	real := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "all-parsed", ReadOnly: true}, s.token, "")
	if real.Code != http.StatusOK {
		t.Fatalf("global REC protection failed: %s", real.Body.String())
	}
	if decodeResponse(t, real)["total"] != float64(2) {
		t.Fatalf("not all valid parsed RECs were included: %s", real.Body.String())
	}
	status, err := os.Stat(rec)
	if err != nil || status.Mode().Perm()&0222 != 0 {
		t.Fatal("global protected REC is writable")
	}
	cleared := request(s, http.MethodPost, "/api/rec-protection",
		recProtectionRequest{Scope: "all-parsed", ReadOnly: false}, s.token, "")
	if cleared.Code != http.StatusOK {
		t.Fatal(cleared.Body.String())
	}
}

func TestRecProtectionAPIRejectsBadMethodsAndOrigins(t *testing.T) {
	s, demo, _ := prepareGuiReplayFixture(t, parser.ModeFull)
	req := recProtectionRequest{Scope: "parsed", Mode: "full", Path: demo, ReadOnly: true}
	for _, check := range []struct {
		method string
		origin string
		status int
	}{
		{http.MethodPut, "", http.StatusMethodNotAllowed},
		{http.MethodPost, "https://evil.example", http.StatusForbidden},
	} {
		got := request(s, check.method, "/api/rec-protection", req, s.token, check.origin)
		if got.Code != check.status {
			t.Fatalf("%s %s: got %d expected %d", check.method, check.origin, got.Code, check.status)
		}
	}
}
