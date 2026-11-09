package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// Voice actions must never re-run the REC encoder nor accept arbitrary client
// paths, even when the source voice index cannot currently be decoded.
func TestGameVoiceJobsGuardPathModesAndKeepExistingREC(t *testing.T) {
	s, demo, _ := prepareGuiReplayFixture(t, parser.ModeFull)
	rec := filepath.Join(s.config.OutputDir, "full", "de_inferno", "fixture", "round1", "CT", "player.rec")
	before, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []jobRequest{
		{Operation: "voice-install", Scope: "library", Path: demo, Mode: "all"},
		{Operation: "voice-uninstall", Scope: "library", Path: demo, Mode: "all"},
		{Operation: "voice-decode", Scope: "installed", Path: demo},
		{Operation: "entity-audit", Scope: "installed", Path: demo},
		{Operation: "entity-audit", Scope: "game", Path: demo},
		{Operation: "entity-audit", Scope: "library", Path: filepath.Join(t.TempDir(), "external.dem")},
		{Operation: "voice-install", Scope: "game", Path: demo, Mode: "full"},
		{Operation: "voice-decode", Scope: "library", Path: filepath.Join(t.TempDir(), "external.dem")},
	} {
		result := request(s, http.MethodPost, "/api/jobs", req, s.token, "")
		if result.Code != http.StatusBadRequest {
			t.Fatalf("unsafe voice job accepted (%+v): %d %s", req, result.Code, result.Body.String())
		}
	}
	decode := request(s, http.MethodPost, "/api/jobs", jobRequest{Operation: "voice-decode", Scope: "library", Path: demo}, s.token, "")
	if decode.Code != http.StatusAccepted {
		t.Fatalf("voice-only job rejected: %s", decode.Body.String())
	}
	done := waitForJob(t, s, decodeResponse(t, decode)["id"].(string))
	if done.State != "error" {
		t.Fatalf("no csgove/valid voice should fail gracefully: %+v", done)
	}
	after, err := os.ReadFile(rec)
	if err != nil || string(after) != string(before) {
		t.Fatal("voice-only decode overwrote an existing REC")
	}
	// Existing equipment REC and item data are equally protected: even an
	// invalid source Demo must fail inside a separate audit job.
	entity := request(s, http.MethodPost, "/api/jobs",
		jobRequest{Operation: "entity-audit", Scope: "library", Path: demo}, s.token, "")
	if entity.Code != http.StatusAccepted {
		t.Fatalf("entity audit job rejected: %s", entity.Body.String())
	}
	entityResult := waitForJob(t, s, decodeResponse(t, entity)["id"].(string))
	if entityResult.State != "error" {
		t.Fatalf("fixture has no actual event stream; should fail without touching REC: %+v", entityResult)
	}
	latest, err := os.ReadFile(rec)
	if err != nil || string(latest) != string(before) {
		t.Fatal("entity audit overwrote the REC")
	}
}
