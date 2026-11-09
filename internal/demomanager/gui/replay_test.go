package gui

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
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
