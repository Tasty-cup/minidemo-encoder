package gui

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func TestVoiceAdoptAndUninstallJobsAreVisibleAndScopedToLibrary(t *testing.T) {
	s, source, _ := prepareGuiReplayFixture(t, parser.ModeFull)
	sound := filepath.Join(s.config.GameDir, "sound", "botrec", "full", "de_inferno", "fixture")
	clipDir := filepath.Join(sound, "round1", "CT")
	if err := os.MkdirAll(clipDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sound, "voice_info.json"), []byte(`[{"round":1,"speeches":[{"file_name":"clip.mp3"}]}]`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clipDir, "clip.mp3"), make([]byte, 600), 0644); err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/replay-plan?mode=all&path=" + url.QueryEscape(source)
	before := request(s, http.MethodGet, endpoint, nil, s.token, "")
	if before.Code != http.StatusOK {
		t.Fatal(before.Body.String())
	}
	getMode := func(raw map[string]interface{}) map[string]interface{} {
		t.Helper()
		for _, m := range raw["modes"].([]interface{}) {
			row := m.(map[string]interface{})
			if row["mode"] == "full" {
				return row
			}
		}
		t.Fatal("full mode missing")
		return nil
	}
	rows := decodeResponse(t, before)
	voice := getMode(rows)["voice"].(map[string]interface{})
	if voice["status"] != "ready" || voice["managed"] != false {
		t.Fatalf("manual voice not reported: %+v", voice)
	}
	for _, req := range []jobRequest{
		{Operation: "voice-adopt", Scope: "library", Path: source, Mode: "all"},
		{Operation: "voice-adopt", Scope: "game", Path: source, Mode: "full"},
		{Operation: "voice-adopt", Scope: "library", Path: filepath.Join(t.TempDir(), "outside.dem"), Mode: "full"},
	} {
		res := request(s, http.MethodPost, "/api/jobs", req, s.token, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("unsafe operation accepted: %+v %s", req, res.Body.String())
		}
	}
	start := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "voice-adopt", Scope: "library", Path: source, Mode: "full"}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatal(start.Body.String())
	}
	done := waitForJob(t, s, decodeResponse(t, start)["id"].(string))
	if done.State != "done" {
		t.Fatalf("manual voice adoption failed: %+v", done)
	}
	managed := decodeResponse(t, request(s, http.MethodGet, endpoint, nil, s.token, ""))
	v := getMode(managed)["voice"].(map[string]interface{})
	if v["managed"] != true {
		t.Fatalf("voice not managed after adoption: %+v", v)
	}
	uninstall := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "voice-uninstall", Scope: "library", Path: source, Mode: "full"}, s.token, "")
	if uninstall.Code != http.StatusAccepted {
		t.Fatal(uninstall.Body.String())
	}
	finished := waitForJob(t, s, decodeResponse(t, uninstall)["id"].(string))
	if finished.State != "done" {
		t.Fatalf("voice uninstall failed: %+v", finished)
	}
	if _, err := os.Stat(sound); !os.IsNotExist(err) {
		t.Fatalf("voice still installed: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("game voice uninstall deleted original demo")
	}
}
