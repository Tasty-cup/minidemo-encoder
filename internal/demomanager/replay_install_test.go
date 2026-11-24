package demomanager

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func makeHeaderDemo(t *testing.T, path, mapName string) {
	t.Helper()
	var b bytes.Buffer
	b.Write([]byte{'H', 'L', '2', 'D', 'E', 'M', 'O', 0})
	for _, v := range []int32{4, 13747} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"test-server", "test-client", mapName, "csgo"} {
		field := make([]byte, 260)
		copy(field, s)
		b.Write(field)
	}
	if err := binary.Write(&b, binary.LittleEndian, float32(10.0)); err != nil {
		t.Fatal(err)
	}
	for _, v := range []int32{1280, 640, 1} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, b.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

func replayFixture(t *testing.T) (*Config, string, string, string) {
	t.Helper()
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	game := filepath.Join(root, "CSGO", "csgo")
	lib := filepath.Join(root, "library")
	for _, path := range []string{game, lib, filepath.Join(game, "addons", "sourcemod", "data", "botmimic"), filepath.Join(game, "addons", "sourcemod", "plugins")} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(game, "addons", "sourcemod", "plugins", "bot_replay.smx"), []byte("synthetic plugin marker"), 0644); err != nil {
		t.Fatal(err)
	}
	demo := filepath.Join(lib, "match.dem")
	makeHeaderDemo(t, demo, "de_mirage")
	c := DefaultConfig(root)
	if err := c.SetGameDir(game); err != nil {
		t.Fatal(err)
	}
	if err := c.SetLibraryDir(lib); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []parser.PlaybackMode{parser.ModePreGame, parser.ModeFull} {
		dir := filepath.Join(c.OutputDir, string(mode), "de_mirage", "match")
		if err := os.MkdirAll(filepath.Join(dir, "round1", "T"), 0755); err != nil {
			t.Fatal(err)
		}
		for _, filename := range []string{"purchases_raw.json", "money.json", "c4_holders.json", "spawns.json", "players_info.json", "rounds.json", "demo_info.json"} {
			if err := os.WriteFile(filepath.Join(dir, filename), []byte("{}"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		purchases := `{"round1":{"T":{"p1.rec":["ak47"]}}}`
		if mode == parser.ModeFull {
			purchases = `{"round1":{"T":{"p1.rec":{"initial_inventory":[],"purchases":[]}}}}`
			_ = os.WriteFile(filepath.Join(dir, "freeze.txt"), []byte("round1: 20\n"), 0644)
			_ = os.WriteFile(filepath.Join(dir, "chat.json"), []byte("[]"), 0644)
		}
		if err := os.WriteFile(filepath.Join(dir, "purchases.json"), []byte(purchases), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "round1", "T", "p1.rec"), []byte{0xEF, 0xBE, 0xAD, 0xDE, 2, 0, 0, 0, 0, 0}, 0644); err != nil {
			t.Fatal(err)
		}
	}
	return c, filepath.Join(root, "settings", "manager.json"), demo, game
}

func TestReplayModesInstallUninstallIndependently(t *testing.T) {
	c, configFile, demo, game := replayFixture(t)
	records, err := c.InstallReplay(demo, parser.ModeAll, configFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || len(c.ManagedReplays()) != 2 {
		t.Fatalf("expected two installed modes: %+v", records)
	}
	for _, mode := range []string{"pregame", "full"} {
		dest := filepath.Join(game, "addons", "sourcemod", "data", "botmimic", mode, "de_mirage", "match")
		if _, err := os.Stat(filepath.Join(dest, "round1", "T", "p1.rec")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dest, "purchases.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(game, "match.dem")); !os.IsNotExist(err) {
			t.Fatalf("wrongly installed raw demo: %v", err)
		}
	}
	reloaded, err := Load(configFile, t.TempDir())
	if err != nil || len(reloaded.ManagedReplays()) != 2 {
		t.Fatalf("records not persisted: %+v %v", reloaded, err)
	}
	if _, err := reloaded.InstallReplay(demo, parser.ModeFull, configFile); err == nil {
		t.Fatal("duplicate install overwrote a preset")
	}
	if err := reloaded.UninstallReplay(records[0].Destination, configFile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(records[0].Destination); !os.IsNotExist(err) {
		t.Fatal("requested mode still installed")
	}
	if _, err := os.Stat(records[1].Destination); err != nil {
		t.Fatal("other mode removed")
	}
	if err := reloaded.UninstallReplay(records[1].Destination, configFile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(demo); err != nil {
		t.Fatal("original demo removed")
	}
	if len(reloaded.ManagedReplays()) != 0 {
		t.Fatal("installation record not deleted")
	}
}

func TestReplayUninstallProtectsModifiedAndUnmanagedData(t *testing.T) {
	c, configFile, demo, game := replayFixture(t)
	records, err := c.InstallReplay(demo, parser.ModeFull, configFile)
	if err != nil {
		t.Fatal(err)
	}
	dest := records[0].Destination
	file := filepath.Join(dest, "round1", "T", "p1.rec")
	if err := os.WriteFile(file, []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallReplay(dest, configFile); err == nil {
		t.Fatal("modified file should not be removed")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal("modified installed preset was deleted")
	}
	untracked := filepath.Join(game, "addons", "sourcemod", "data", "botmimic", "full", "de_inferno", "old")
	_ = os.MkdirAll(untracked, 0755)
	_ = os.WriteFile(filepath.Join(untracked, "keep.txt"), []byte("keep"), 0644)
	if err := c.UninstallReplay(untracked, configFile); err == nil {
		t.Fatal("unmanaged preset should not be deleted")
	}
	if _, err := os.Stat(untracked); err != nil {
		t.Fatal("unmanaged preset removed")
	}
}

func TestReplayOutputValidationAndNoPartialModes(t *testing.T) {
	c, configFile, demo, game := replayFixture(t)
	full := filepath.Join(c.OutputDir, "full", "de_mirage", "match")
	if err := os.Remove(filepath.Join(full, "purchases.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InstallReplay(demo, parser.ModeAll, configFile); err == nil {
		t.Fatal("invalid full output should fail both-mode deployment")
	}
	pregame := filepath.Join(game, "addons", "sourcemod", "data", "botmimic", "pregame", "de_mirage", "match")
	if _, err := os.Stat(pregame); !os.IsNotExist(err) {
		t.Fatal("half-installed pregame after full failure")
	}
	if err := os.WriteFile(filepath.Join(full, "purchases.json"), []byte(`{"round1":{"T":{"p1.rec":{"initial_inventory":[],"purchases":[]}}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InstallReplay(demo, parser.ModeAll, configFile); err != nil {
		t.Fatal(err)
	}
}

func TestReplayOutputDetectsInvalidRecAndExistingPreset(t *testing.T) {
	c, configFile, demo, game := replayFixture(t)
	rec := filepath.Join(c.OutputDir, "pregame", "de_mirage", "match", "round1", "T", "p1.rec")
	if err := os.WriteFile(rec, []byte("invalid"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InstallReplay(demo, parser.ModePreGame, configFile); err == nil || !strings.Contains(err.Error(), "magic") {
		t.Fatalf("bad REC header was accepted: %v", err)
	}
	if err := os.WriteFile(rec, []byte{0xEF, 0xBE, 0xAD, 0xDE, 2, 0, 0, 0, 0, 0}, 0644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(game, "addons", "sourcemod", "data", "botmimic", "pregame", "de_mirage", "match")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dest, "original.rec")
	_ = os.WriteFile(sentinel, []byte("untouched"), 0644)
	if _, err := c.InstallReplay(demo, parser.ModePreGame, configFile); err == nil {
		t.Fatal("untracked original preset overwritten")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
		t.Fatal("sentinel was overwritten")
	}
}

func TestReplayIdentityMatchesEncoder(t *testing.T) {
	_, _, demo, _ := replayFixture(t)
	mapName, demoName, err := parser.ReplayOutputIdentity(demo)
	if err != nil || mapName != "de_mirage" || demoName != "match" {
		t.Fatalf("bad demo header: %s/%s %v", mapName, demoName, err)
	}
}

func TestExistingReplayCanBeAdoptedAndSafelyUninstalled(t *testing.T) {
	c, configFile, demo, _ := replayFixture(t)
	sources, err := c.ReplaySources(demo, parser.ModeFull)
	if err != nil {
		t.Fatal(err)
	}
	source := sources[0]
	files, err := regularReplayFiles(source.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(source.Destination, 0755); err != nil {
		t.Fatal(err)
	}
	if err := copyReplayFiles(source.Path, source.Destination, files); err != nil {
		t.Fatal(err)
	}
	found, err := c.ExistingReplays()
	if err != nil || len(found) != 1 || found[0].Managed {
		t.Fatalf("existing replay not discovered as unmanaged: %+v %v", found, err)
	}
	if err := c.AdoptReplay(filepath.Join(t.TempDir(), "unknown"), configFile); err == nil {
		t.Fatal("arbitrary outside directory was adopted")
	}
	if err := c.AdoptReplay(source.Destination, configFile); err != nil {
		t.Fatal(err)
	}
	if len(c.ManagedReplays()) != 1 {
		t.Fatal("adoption did not persist registry")
	}
	found, err = c.ExistingReplays()
	if err != nil || !found[0].Managed {
		t.Fatal("adopted preset not marked as managed")
	}
	if err := c.UninstallReplay(source.Destination, configFile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source.Destination); !os.IsNotExist(err) {
		t.Fatal("adopted preset not removed")
	}
	if _, err := os.Stat(source.Path); err != nil {
		t.Fatal("encoder source should remain after uninstall")
	}
}

func TestLegacyLowercaseTeamDirectoriesCanBeManaged(t *testing.T) {
	c, configFile, _, game := replayFixture(t)
	dest := filepath.Join(game, "addons", "sourcemod", "data", "botmimic", "full", "de_inferno", "legacy")
	for _, team := range []string{"ct", "t"} {
		if err := os.MkdirAll(filepath.Join(dest, "round1", team), 0755); err != nil {
			t.Fatal(err)
		}
		name := "AlienWalker.rec"
		if team == "t" {
			name = "A_Slurpie.rec"
		}
		if err := os.WriteFile(filepath.Join(dest, "round1", team, name), []byte{0xef, 0xbe, 0xad, 0xde, 2, 0, 0, 0, 0}, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.AdoptReplay(dest, configFile); err != nil {
		t.Fatalf("legacy lowercase t/ct should be supported: %v", err)
	}
	if len(c.ManagedReplays()) != 1 {
		t.Fatal("adopted lowercase replay was not registered")
	}
	if err := c.UninstallReplay(dest, configFile); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyDirectoryValidationStillRejectsIncorrectRecPaths(t *testing.T) {
	for _, relative := range []string{
		filepath.Join("roundzero", "CT", "p.rec"),
		filepath.Join("round0", "ct", "p.rec"),
		filepath.Join("round1", "ct", "subdir", "p.rec"),
		filepath.Join("round1", "nonteam", "p.rec"),
	} {
		t.Run(relative, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, relative)
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte{0xef, 0xbe, 0xad, 0xde, 2}, 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := regularReplayFiles(dir); err == nil {
				t.Fatalf("malformed REC layout accepted: %s", relative)
			}
		})
	}
}

func TestReplayPlanAndMissingModeDeploymentPreserveExisting(t *testing.T) {
	c, settingsPath, demo, _ := replayFixture(t)
	initial, err := c.PlanReplay(demo, parser.ModeAll)
	if err != nil || len(initial.Modes) != 2 {
		t.Fatalf("planning failed: %+v %v", initial, err)
	}
	if initial.Map != "de_mirage" || initial.Demo != "match" {
		t.Fatalf("wrong map/preset in preview: %+v", initial)
	}
	for _, entry := range initial.Modes {
		if entry.Status != "missing" || !entry.OutputReady {
			t.Fatalf("expected missing mode with a ready source: %+v", entry)
		}
	}
	full, err := c.InstallReplay(demo, parser.ModeFull, settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	// A manually installed folder is real, but must never be adopted or
	// replaced implicitly, even if the current parser output is different.
	delete(c.ReplayInstalls, pathKey(full[0].Destination))
	sentinel := filepath.Join(full[0].Destination, "manual-note.txt")
	if err := os.WriteFile(sentinel, []byte("keep this"), 0644); err != nil {
		t.Fatal(err)
	}
	plan, err := c.PlanReplay(demo, parser.ModeAll)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Modes[0].Status != "missing" || plan.Modes[1].Status != "existing" {
		t.Fatalf("expected pregame pending and full unmanaged: %+v", plan.Modes)
	}
	installed, skipped, err := c.InstallMissingReplay(demo, parser.ModeAll, settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 1 || installed[0].Mode != parser.ModePreGame || len(skipped) != 1 || skipped[0].Mode != parser.ModeFull {
		t.Fatalf("missing mode was not installed independently: added=%+v skipped=%+v", installed, skipped)
	}
	if bytes, err := os.ReadFile(sentinel); err != nil || string(bytes) != "keep this" {
		t.Fatal("existing unmanaged replay was modified")
	}
	installed, skipped, err = c.InstallMissingReplay(demo, parser.ModeAll, settingsPath)
	if err != nil || len(installed) != 0 || len(skipped) != 2 {
		t.Fatalf("repeating install should be a safe no-op: added=%+v skipped=%+v err=%v", installed, skipped, err)
	}
}
