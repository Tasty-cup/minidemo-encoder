package demomanager

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func setupChangedManagedReplay(t *testing.T) (*Config, string, string, string, []byte) {
	t.Helper()
	c, configPath, demo, game := replayFixture(t)
	installed, err := c.InstallReplay(demo, parser.ModeFull, configPath)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(c.OutputDir, "full", "de_mirage", "match", "round1", "T", "p1.rec")
	original, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	updated := bytes.Clone(original)
	updated[len(updated)-1] ^= 0x01
	if err := os.WriteFile(src, updated, 0644); err != nil {
		t.Fatal(err)
	}
	// The voice directory must remain untouched when changing an REC.
	voice := filepath.Join(game, "sound", "botrec", "full", "de_mirage", "match")
	if err := os.MkdirAll(voice, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(voice, "voice_info.json"), []byte("voice-sentinel"), 0644); err != nil {
		t.Fatal(err)
	}
	return c, configPath, demo, installed[0].Destination, original
}

func TestReplaceManagedReplayPreservesOldRECVoiceAndRegistry(t *testing.T) {
	c, config, demo, dest, original := setupChangedManagedReplay(t)
	installed, backup, err := c.ReplaceManagedReplay(demo, parser.ModeFull, config)
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" || filepath.Clean(backup) == filepath.Clean(dest) {
		t.Fatalf("missing isolated backup: %s", backup)
	}
	if installed.Mode != parser.ModeFull || installed.Destination != dest {
		t.Fatalf("unexpected installed: %+v", installed)
	}
	backupRec := filepath.Join(backup, "round1", "T", "p1.rec")
	if actual, err := os.ReadFile(backupRec); err != nil || !bytes.Equal(actual, original) {
		t.Fatalf("old REC backup not preserved: %v", err)
	}
	newRec := filepath.Join(dest, "round1", "T", "p1.rec")
	sourceRec := filepath.Join(c.OutputDir, "full", "de_mirage", "match", "round1", "T", "p1.rec")
	actual, err := os.ReadFile(newRec)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(sourceRec)
	if err != nil || !bytes.Equal(actual, source) || bytes.Equal(actual, original) {
		t.Fatal("replacement file content mismatch")
	}
	voice := filepath.Join(c.GameDir, "sound", "botrec", "full", "de_mirage", "match", "voice_info.json")
	if contents, err := os.ReadFile(voice); err != nil || string(contents) != "voice-sentinel" {
		t.Fatal("voice was modified")
	}
	reloaded, err := Load(config, filepath.Dir(c.OutputDir))
	if err != nil {
		t.Fatal(err)
	}
	recorded, ok := reloaded.installedReplayByPath(dest)
	if !ok {
		t.Fatal("registry lost new installation")
	}
	if err := reloaded.ValidateManagedReplay(recorded); err != nil {
		t.Fatalf("new installed replay not managed: %v", err)
	}
	if _, _, err := reloaded.ReplaceManagedReplay(demo, parser.ModeFull, config); err == nil || !strings.Contains(err.Error(), "identical") {
		t.Fatalf("same REC should not be reinstalled: %v", err)
	}
}

func TestReplaceManagedReplayFailedSettingsSaveRollsBack(t *testing.T) {
	c, _, demo, dest, original := setupChangedManagedReplay(t)
	badSettings := t.TempDir() // directory cannot be atomically replaced by config JSON
	_, backup, err := c.ReplaceManagedReplay(demo, parser.ModeFull, badSettings)
	if err == nil {
		t.Fatal("should reject registry save failure")
	}
	if backup != "" {
		t.Fatalf("rollback left backup at %q: %v", backup, err)
	}
	actual, err := os.ReadFile(filepath.Join(dest, "round1", "T", "p1.rec"))
	if err != nil || !bytes.Equal(actual, original) {
		t.Fatalf("old REC not restored: %v", err)
	}
	if existing, ok := c.installedReplayByPath(dest); !ok || c.ValidateManagedReplay(existing) != nil {
		t.Fatal("original registry not restored")
	}
}

func TestReplaceManagedReplayRejectsUnownedOrTampered(t *testing.T) {
	c, config, demo, dest, _ := setupChangedManagedReplay(t)
	owned, key := c.installedReplayByPath(dest)
	if !key {
		t.Fatal("missing installed fixture")
	}
	delete(c.ReplayInstalls, pathKey(dest))
	if _, _, err := c.ReplaceManagedReplay(demo, parser.ModeFull, config); err == nil || !strings.Contains(err.Error(), "not managed") {
		t.Fatalf("unmanaged replay was replaced: %v", err)
	}
	c.ReplayInstalls[pathKey(dest)] = owned
	if err := os.WriteFile(filepath.Join(dest, "custom-file.txt"), []byte("user data"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ReplaceManagedReplay(demo, parser.ModeFull, config); err == nil || !strings.Contains(err.Error(), "original replay") {
		t.Fatalf("tampered replay was replaced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "custom-file.txt")); err != nil {
		t.Fatalf("user file was removed: %v", err)
	}
}
