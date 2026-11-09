package demomanager

import (
	"context"
	"encoding/json"
	"github.com/hx-w/minidemo-encoder/internal/parser"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVoiceWAVSteamIDSupportsCsgoveFileNames(t *testing.T) {
	for _, tt := range []struct {
		filename string
		want     uint64
	}{
		{"76561198000000001.wav", 76561198000000001},
		{"sp1cay_AWP_Penta_1Bullet5Kills_inferno_tick-123000_AlienWalker_76561198873768963.wav", 76561198873768963},
		{"match_A_Slurpie_76561197993490770.wav", 76561197993490770},
		{"76561198000000001", 76561198000000001},
	} {
		got, err := voiceWAVSteamID(tt.filename)
		if err != nil || got != tt.want {
			t.Errorf("%q: got %d, %v; want %d", tt.filename, got, err, tt.want)
		}
	}
	for _, name := range []string{"match.wav", "demo_123.wav", "match_76561198000000001_name.wav", "match_7656119800000000x.wav"} {
		if got, err := voiceWAVSteamID(name); err == nil {
			t.Errorf("malformed WAV ID accepted: %s -> %d", name, got)
		}
	}
}
func TestInstallVoicePackPublishesPerSpeakerMP3Atomically(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed; voice packaging requires ffmpeg")
	}
	c, _, demo, game := replayFixture(t)
	manifestRoot := filepath.Join(c.OutputDir, "voice", "de_mirage", "match")
	if err := os.MkdirAll(manifestRoot, 0755); err != nil {
		t.Fatal(err)
	}
	wavName := "match_Alice_With_Underscores_76561198000000001.wav"
	wavPath := filepath.Join(manifestRoot, wavName)
	cmd := exec.Command(ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-ar", "22050", "-ac", "1", "-c:a", "pcm_s16le", wavPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic WAV creation: %v: %s", err, out)
	}
	wavBefore, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest := parser.VoiceManifest{
		SchemaVersion: 1, Demo: "match", Map: "de_mirage",
		Status: "indexed", AudioMode: parser.VoiceSplitFull, PacketCount: 4,
		DemoSeconds: 6, AudioFiles: []string{wavName},
		Turns: []parser.VoiceTurn{
			{SteamID64: 76561198000000001, PlayerName: "Alice", Team: "T", PeriodKind: "official", Round: 1, LifeState: "alive", FirstPacketSeconds: 0.5, LastPacketSeconds: 1.3, SecondsFromPeriodStart: 0.25},
			{SteamID64: 76561198000000001, PlayerName: "Alice", Team: "CT", PeriodKind: "official", Round: 2, LifeState: "alive", FirstPacketSeconds: 2.5, LastPacketSeconds: 3.0, SecondsFromPeriodStart: 0.4},
			{SteamID64: 76561198000000001, PlayerName: "Alice", Team: "spectator", PeriodKind: "warmup", Round: 0, FirstPacketSeconds: 1.1, LastPacketSeconds: 1.2},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifestRoot, "voice.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	updates := 0
	result, err := c.InstallVoicePack(context.Background(), demo, parser.ModeFull, func(done, total int) {
		updates++
		if done > total {
			t.Error("progress exceeds total")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Clips != 2 || result.Skipped != 1 || updates < 2 {
		t.Fatalf("voice pack mismatch: %+v / %d", result, updates)
	}
	root := filepath.Join(game, "sound", "botrec", "full", "de_mirage", "match")
	if filepath.Clean(result.Destination) != root {
		t.Fatalf("unexpected output: %s", result.Destination)
	}
	var rounds []voiceRound
	bytes, err := os.ReadFile(filepath.Join(root, "voice_info.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(bytes, &rounds); err != nil {
		t.Fatal(err)
	}
	if len(rounds) != 2 || len(rounds[0].Speeches) != 1 || rounds[0].Speeches[0].PlayerName != "Alice" ||
		rounds[0].Speeches[0].StartTime != 0.25 || !rounds[0].Speeches[0].IsAlive {
		t.Fatalf("wrong SourceMod voice format: %+v", rounds)
	}
	for _, v := range rounds {
		team := "t"
		if v.Round == 2 {
			team = "ct"
		}
		clip := filepath.Join(root, "round"+string(rune('0'+v.Round)), team, v.Speeches[0].FileName)
		if info, err := os.Stat(clip); err != nil || info.Size() < 300 {
			t.Fatalf("missing MP3: %s %v", clip, err)
		}
	}
	after, err := os.ReadFile(wavPath)
	if err != nil || string(after) != string(wavBefore) {
		t.Fatal("packager modified the source WAV")
	}
	if _, err := c.InstallVoicePack(context.Background(), demo, parser.ModeFull, nil); err == nil {
		t.Fatal("voice pack overwrite allowed")
	}
	ready := c.InspectGameVoice("full", "de_mirage", "match")
	if ready.Status != "ready" || ready.Clips != 2 || !ready.Managed {
		t.Fatalf("new audio not recognized: %+v", ready)
	}
	// The uninstall operation must validate every generated clip hash before
	// deleting anything; user edits and extra files must be preserved.
	clip := filepath.Join(root, "round1", "t", rounds[0].Speeches[0].FileName)
	backup, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clip, []byte("modified by player"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallVoicePack(demo, parser.ModeFull); err == nil {
		t.Fatal("modified voice clip was deleted")
	}
	if err := os.WriteFile(clip, backup, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "custom.txt"), []byte("hand-added"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallVoicePack(demo, parser.ModeFull); err == nil {
		t.Fatal("unexpected extra files should block uninstall")
	}
	if err := os.Remove(filepath.Join(root, "custom.txt")); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallVoicePack(demo, parser.ModeFull); err != nil {
		t.Fatalf("uninstalling intact owned voice failed: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("owned voice folder still exists")
	}
	if _, err := os.Stat(wavPath); err != nil {
		t.Fatal("uninstall removed original WAV")
	}
}
func TestVoicePackRefusesIndexWithoutTouchingGame(t *testing.T) {
	c, _, demo, game := replayFixture(t)
	root := filepath.Join(c.OutputDir, "voice", "de_mirage", "match")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"status":"indexed","audio_mode":"index","packet_count":15,"audio_files":[]}`)
	if err := os.WriteFile(filepath.Join(root, "voice.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InstallVoicePack(context.Background(), demo, parser.ModeFull, nil); err == nil {
		t.Fatal("indexed metadata treated as playable audio")
	}
	if _, err := os.Stat(filepath.Join(game, "sound", "botrec", "full", "de_mirage", "match")); !os.IsNotExist(err) {
		t.Fatal("failed voice install touched game voice files")
	}
}

func TestVoiceTeamInferenceFromRecordedRoundAndSpeaker(t *testing.T) {
	c, _, _, _ := replayFixture(t)
	base := filepath.Join(c.OutputDir, "full", "de_mirage", "match")
	// Round1 T is in the stock replay fixture; the voice stream's team can
	// still be unknown. Voice should follow the assigned REC bot, not a guess.
	mapped := c.voiceTeamsFromREC(parser.ModeFull, "de_mirage", "match")
	if mapped["1|p1"] != "T" {
		t.Fatalf("REC team not available: %+v", mapped)
	}
	other := filepath.Join(base, "round2", "ct")
	if err := os.MkdirAll(other, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "Soldier.rec"), []byte{0xef, 0xbe, 0xad, 0xde, 2}, 0644); err != nil {
		t.Fatal(err)
	}
	mapped = c.voiceTeamsFromREC(parser.ModeFull, "de_mirage", "match")
	if mapped["2|soldier"] != "CT" {
		t.Fatalf("case-insensitive legacy CT record not mapped: %+v", mapped)
	}
	conflicting := filepath.Join(base, "round2", "t")
	if err := os.MkdirAll(conflicting, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conflicting, "Soldier.rec"), []byte{0xef, 0xbe, 0xad, 0xde, 2}, 0644); err != nil {
		t.Fatal(err)
	}
	mapped = c.voiceTeamsFromREC(parser.ModeFull, "de_mirage", "match")
	if mapped["2|soldier"] != "" {
		t.Fatalf("conflicting teams should not assign a speaker arbitrarily: %+v", mapped)
	}
}
