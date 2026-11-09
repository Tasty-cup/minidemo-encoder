package demomanager

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func TestAdoptManualVoicePackThenSafeUninstall(t *testing.T) {
	c, _, demo, game := replayFixture(t)
	root := filepath.Join(game, "sound", "botrec", "full", "de_mirage", "match")
	clipDir := filepath.Join(root, "round1", "t")
	if err := os.MkdirAll(clipDir, 0755); err != nil {
		t.Fatal(err)
	}
	manual := []byte(`[{"round":1,"speeches":[{"file_name":"someone.mp3"}]}]`)
	if err := os.WriteFile(filepath.Join(root, "voice_info.json"), manual, 0644); err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(clipDir, "someone.mp3")
	original := make([]byte, 512)
	copy(original, []byte("ID3"))
	if err := os.WriteFile(clip, original, 0644); err != nil {
		t.Fatal(err)
	}
	stat := c.InspectGameVoice("full", "de_mirage", "match")
	if stat.Status != "ready" || stat.Managed {
		t.Fatalf("manually installed sound must be recognized as unmanaged: %+v", stat)
	}
	count, err := c.AdoptVoicePack(demo, parser.ModeFull)
	if err != nil || count != 1 {
		t.Fatalf("adoption failed: count=%d err=%v", count, err)
	}
	after, err := os.ReadFile(clip)
	if err != nil || string(after) != string(original) {
		t.Fatal("adoption modified the installed sound")
	}
	owned := c.InspectGameVoice("full", "de_mirage", "match")
	if owned.Status != "ready" || !owned.Managed {
		t.Fatalf("adoption marker not recognized: %+v", owned)
	}
	if _, err := c.AdoptVoicePack(demo, parser.ModeFull); err == nil {
		t.Fatal("already managed pack was re-adopted")
	}
	if err := c.UninstallVoicePack(demo, parser.ModeFull); err != nil {
		t.Fatalf("adopted voice should uninstall: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("adopted pack still exists: %v", err)
	}
	if _, err := os.Stat(demo); err != nil {
		t.Fatal("uninstall destroyed demo")
	}
}

func TestAdoptVoicePackRefusesPartialAndTamperedPreset(t *testing.T) {
	c, _, demo, game := replayFixture(t)
	root := filepath.Join(game, "sound", "botrec", "pregame", "de_mirage", "match")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "voice_info.json"), []byte(`[{"round":1,"speeches":[{"file_name":"missing.mp3"}]}]`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AdoptVoicePack(demo, parser.ModePreGame); err == nil {
		t.Fatal("incomplete manual voice pack accepted")
	}
	if _, err := os.Stat(filepath.Join(root, voiceOwnershipFile)); !os.IsNotExist(err) {
		t.Fatal("failed adoption wrote marker")
	}
	clipDir := filepath.Join(root, "round1", "ct")
	if err := os.MkdirAll(clipDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clipDir, "missing.mp3"), make([]byte, 200), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AdoptVoicePack(demo, parser.ModePreGame); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hand_added.txt"), []byte("do not delete"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallVoicePack(demo, parser.ModePreGame); err == nil {
		t.Fatal("voice uninstall should block user-added file")
	}
	if _, err := os.Stat(filepath.Join(root, "hand_added.txt")); err != nil {
		t.Fatal("manual content incorrectly removed")
	}
}
