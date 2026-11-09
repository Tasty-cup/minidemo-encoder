package gui

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func prepareGuiReplayFixture(t *testing.T, mode parser.PlaybackMode) (*Service, string, string) {
	t.Helper()
	s, _, source, game := guiFixture(t)
	var b bytes.Buffer
	b.Write([]byte{'H', 'L', '2', 'D', 'E', 'M', 'O', 0})
	for _, v := range []int32{4, 13747} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	for _, value := range []string{"server", "client", "de_inferno", "csgo"} {
		name := make([]byte, 260)
		copy(name, value)
		b.Write(name)
	}
	_ = binary.Write(&b, binary.LittleEndian, float32(10))
	for _, v := range []int32{1280, 640, 1} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	if err := os.WriteFile(source, b.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	plugin := filepath.Join(game, "addons", "sourcemod", "plugins")
	data := filepath.Join(game, "addons", "sourcemod", "data", "botmimic")
	for _, path := range []string{plugin, data} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(plugin, "bot_replay.smx"), []byte("mock"), 0644)
	modes := []parser.PlaybackMode{mode}
	if mode == parser.ModeAll {
		modes = []parser.PlaybackMode{parser.ModePreGame, parser.ModeFull}
	}
	for _, mode := range modes {
		dir := filepath.Join(s.config.OutputDir, string(mode), "de_inferno", "fixture")
		if err := os.MkdirAll(filepath.Join(dir, "round1", "CT"), 0755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"purchases_raw.json", "money.json", "c4_holders.json", "spawns.json", "players_info.json", "rounds.json", "demo_info.json"} {
			_ = os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0644)
		}
		purchases := `{"round1":{"CT":{"player.rec":[]}}}`
		if mode == parser.ModeFull {
			purchases = `{"round1":{"CT":{"player.rec":{"initial_inventory":[],"purchases":[]}}}}`
			_ = os.WriteFile(filepath.Join(dir, "freeze.txt"), []byte("round1: 20"), 0644)
			_ = os.WriteFile(filepath.Join(dir, "chat.json"), []byte("[]"), 0644)
		}
		_ = os.WriteFile(filepath.Join(dir, "purchases.json"), []byte(purchases), 0644)
		_ = os.WriteFile(filepath.Join(dir, "round1", "CT", "player.rec"), []byte{0xEF, 0xBE, 0xAD, 0xDE, 2, 0, 0, 0, 0}, 0644)
	}
	return s, source, data
}

func TestGuiReplayInstallAndUninstallJob(t *testing.T) {
	s, source, data := prepareGuiReplayFixture(t, parser.ModeFull)
	// A typo in mode cannot run a parser or install unrequested data.
	invalid := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-install", Scope: "library", Path: source, Mode: "other",
	}, s.token, "")
	if invalid.Code != http.StatusBadRequest {
		t.Fatal("unsupported mode accepted")
	}
	start := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-install", Scope: "library", Path: source, Mode: "full",
	}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatal(start.Body.String())
	}
	job := waitForJob(t, s, decodeResponse(t, start)["id"].(string))
	if job.State != "done" {
		t.Fatalf("replay install failed: %+v", job)
	}
	installed := request(s, http.MethodGet, "/api/installed", nil, s.token, "")
	list := decodeResponse(t, installed)["replays"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("installed list not updated: %s", installed.Body.String())
	}
	dest := filepath.Join(data, "full", "de_inferno", "fixture")
	if _, err := os.Stat(filepath.Join(dest, "round1", "CT", "player.rec")); err != nil {
		t.Fatal(err)
	}
	// The old wrong raw-Demo copy must not appear in game root.
	if _, err := os.Stat(filepath.Join(s.config.GameDir, "fixture.dem")); !os.IsNotExist(err) {
		t.Fatal("raw demo was copied")
	}
	deleteJob := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-uninstall", Scope: "installed", Path: dest,
	}, s.token, "")
	if deleteJob.Code != http.StatusAccepted {
		t.Fatal(deleteJob.Body.String())
	}
	result := waitForJob(t, s, decodeResponse(t, deleteJob)["id"].(string))
	if result.State != "done" {
		t.Fatalf("replay uninstall failed: %+v", result)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("replay directory still exists")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("original demo was removed")
	}
	unknown := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-uninstall", Scope: "installed", Path: dest,
	}, s.token, "")
	if unknown.Code != http.StatusBadRequest {
		t.Fatal("untracked delete allowed")
	}
}

func TestGuiPreviewAndPartialInstallDoNotOverwriteExistingFull(t *testing.T) {
	s, source, data := prepareGuiReplayFixture(t, parser.ModeAll)
	full, err := s.config.InstallReplay(source, parser.ModeFull, s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	fullRec := filepath.Join(full[0].Destination, "round1", "CT", "player.rec")
	before, err := os.ReadFile(fullRec)
	if err != nil {
		t.Fatal(err)
	}
	query := "/api/replay-plan?mode=all&path=" + url.QueryEscape(source)
	view := request(s, http.MethodGet, query, nil, s.token, "")
	if view.Code != http.StatusOK {
		t.Fatal(view.Body.String())
	}
	plan := decodeResponse(t, view)
	if plan["map"] != "de_inferno" || plan["demo"] != "fixture" {
		t.Fatalf("wrong install target preview: %v", plan)
	}
	modes := plan["modes"].([]interface{})
	if modes[0].(map[string]interface{})["status"] != "missing" ||
		modes[1].(map[string]interface{})["status"] != "managed" {
		t.Fatalf("existing full not shown as managed: %v", modes)
	}
	blocked := request(s, http.MethodGet,
		"/api/replay-plan?mode=all&path="+url.QueryEscape(filepath.Join(t.TempDir(), "outside.dem")),
		nil, s.token, "")
	if blocked.Code != http.StatusBadRequest {
		t.Fatal("preview accepted external path")
	}
	start := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-install", Scope: "library", Path: source, Mode: "all",
	}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatal(start.Body.String())
	}
	job := waitForJob(t, s, decodeResponse(t, start)["id"].(string))
	if job.State != "done" || !strings.Contains(job.Message, "已新安装 pregame") ||
		!strings.Contains(job.Message, "full 已在游戏中") {
		t.Fatalf("partial install should succeed without overwriting full: %+v", job)
	}
	if after, err := os.ReadFile(fullRec); err != nil || string(after) != string(before) {
		t.Fatal("existing full recording changed")
	}
	if _, err := os.Stat(filepath.Join(data, "pregame", "de_inferno", "fixture", "round1", "CT", "player.rec")); err != nil {
		t.Fatal("missing pregame not installed")
	}
	start = request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-install", Scope: "library", Path: source, Mode: "full",
	}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatal(start.Body.String())
	}
	job = waitForJob(t, s, decodeResponse(t, start)["id"].(string))
	if job.State != "done" || !strings.Contains(job.Message, "未新安装任何回放") {
		t.Fatalf("already present mode should be a safe no-op: %+v", job)
	}
}

func TestGuiAdoptsLegacyLowercaseReplayWithoutChangingFiles(t *testing.T) {
	s, source, data := prepareGuiReplayFixture(t, parser.ModeFull)
	dest := filepath.Join(data, "full", "de_inferno", "legacy-demo")
	file := filepath.Join(dest, "round1", "ct", "AlienWalker.rec")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	contents := []byte{0xef, 0xbe, 0xad, 0xde, 2, 0, 0, 0, 0}
	if err := os.WriteFile(file, contents, 0644); err != nil {
		t.Fatal(err)
	}
	start := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-adopt", Scope: "installed", Path: dest,
	}, s.token, "")
	if start.Code != http.StatusAccepted {
		t.Fatal(start.Body.String())
	}
	job := waitForJob(t, s, decodeResponse(t, start)["id"].(string))
	if job.State != "done" {
		t.Fatalf("lowercase legacy preset rejected: %+v", job)
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != string(contents) {
		t.Fatal("adoption modified the original REC file")
	}
	uninstall := request(s, http.MethodPost, "/api/jobs", jobRequest{
		Operation: "replay-uninstall", Scope: "installed", Path: dest,
	}, s.token, "")
	if uninstall.Code != http.StatusAccepted {
		t.Fatal(uninstall.Body.String())
	}
	job = waitForJob(t, s, decodeResponse(t, uninstall)["id"].(string))
	if job.State != "done" {
		t.Fatalf("adopted lower-case preset could not be removed safely: %+v", job)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("source Demo was removed")
	}
}
