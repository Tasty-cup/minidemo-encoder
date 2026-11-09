package demomanager

import (
	"github.com/hx-w/minidemo-encoder/internal/parser"
	"os"
	"path/filepath"
	"testing"
)

func TestReplayVoicePreviewSeparatesIndexWAVAndActualGameAudio(t *testing.T) {
	root := t.TempDir()
	c := &Config{GameDir: filepath.Join(root, "csgo"), OutputDir: filepath.Join(root, "output"), VoiceMode: parser.VoiceIndex}
	voice := filepath.Join(c.OutputDir, "voice", "de_inferno", "fixture")
	if err := os.MkdirAll(voice, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(voice, "voice.json")
	writeJSON := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	initial := c.InspectVoiceSource("de_inferno", "fixture")
	if initial.Status != "missing" {
		t.Fatalf("missing export: %+v", initial)
	}
	writeJSON(`{"status":"indexed","packet_count":341,"audio_mode":"index","audio_files":[]}`)
	index := c.InspectVoiceSource("de_inferno", "fixture")
	if index.Status != "index" || index.Packets != 341 || index.WAVFiles != 0 {
		t.Fatalf("an index should not be mistaken for sound: %+v", index)
	}
	sourceGame := c.InspectGameVoice("full", "de_inferno", "fixture")
	if sourceGame.Status != "missing" {
		t.Fatalf("missing game sound was reported installed: %+v", sourceGame)
	}
	writeJSON(`{"status":"indexed","packet_count":341,"audio_mode":"split-full","audio_files":["fixture_123.wav"]}`)
	if status := c.InspectVoiceSource("de_inferno", "fixture"); status.Status != "invalid" {
		t.Fatalf("missing WAV should not be ready: %+v", status)
	}
	wav := make([]byte, 100)
	copy(wav[:4], []byte("RIFF"))
	copy(wav[8:12], []byte("WAVE"))
	if err := os.WriteFile(filepath.Join(voice, "fixture_123.wav"), wav, 0644); err != nil {
		t.Fatal(err)
	}
	decoded := c.InspectVoiceSource("de_inferno", "fixture")
	if decoded.Status != "wav-ready" || decoded.WAVFiles != 1 {
		t.Fatalf("valid WAV: %+v", decoded)
	}
	writeJSON(`{"status":"indexed","packet_count":341,"audio_mode":"split-full","audio_files":["../../outside.wav"]}`)
	if invalid := c.InspectVoiceSource("de_inferno", "fixture"); invalid.Status != "invalid" {
		t.Fatalf("path escape must not be accepted: %+v", invalid)
	}
}

func TestReplayGameVoiceNeedsManifestAndActualClips(t *testing.T) {
	root := t.TempDir()
	c := &Config{GameDir: root}
	voice := filepath.Join(root, "sound", "botrec", "full", "de_inferno", "fixture")
	if err := os.MkdirAll(voice, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(voice, "voice_info.json")
	if err := os.WriteFile(manifest, []byte(`[{"round":1,"speeches":[{"file_name":"a.mp3"},{"file_name":"b.mp3"}]}]`), 0644); err != nil {
		t.Fatal(err)
	}
	stat := c.InspectGameVoice("full", "de_inferno", "fixture")
	if stat.Status != "invalid" || stat.Clips != 0 || stat.Missing != 2 {
		t.Fatalf("metadata-only should not imply sound: %+v", stat)
	}
	team := filepath.Join(voice, "round1", "t")
	if err := os.MkdirAll(team, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(team, "a.mp3"), make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}
	stat = c.InspectGameVoice("full", "de_inferno", "fixture")
	if stat.Status != "partial" || stat.Clips != 1 || stat.Missing != 1 {
		t.Fatalf("partial status: %+v", stat)
	}
	if err := os.WriteFile(filepath.Join(team, "b.mp3"), make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}
	stat = c.InspectGameVoice("full", "de_inferno", "fixture")
	if stat.Status != "ready" || stat.Clips != 2 || stat.Missing != 0 {
		t.Fatalf("ready status: %+v", stat)
	}
	if err := os.WriteFile(manifest, []byte(`[{"round":1,"speeches":[{"file_name":"../../foo.mp3"}]}]`), 0644); err != nil {
		t.Fatal(err)
	}
	stat = c.InspectGameVoice("full", "de_inferno", "fixture")
	if stat.Status != "invalid" {
		t.Fatalf("relative path escape accepted: %+v", stat)
	}
}
