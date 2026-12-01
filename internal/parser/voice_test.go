package parser

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	democommon "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

func TestVoicePeriodAtTick(t *testing.T) {
	periods := []PhaseEvent{
		{Kind: "warmup", StartTick: 10, EndTick: 100},
		{Kind: "knife", Round: 1, StartTick: 110, EndTick: 150},
		{Kind: "restarted", Round: 1, StartTick: 155, EndTick: 180},
		{Kind: "official", Round: 1, StartTick: 200, EndTick: 260},
		{Kind: "official", Round: 2, StartTick: 270},
	}
	for _, tc := range []struct {
		tick  int
		index int
		round int
		kind  string
	}{
		{0, -1, 0, "outside_round"},
		{50, 0, 0, "warmup"},
		{100, -1, 0, "outside_round"},
		{115, 1, 1, "knife"},
		{155, 2, 1, "restarted"},
		{200, 3, 1, "official"},
		{260, -1, 0, "outside_round"},
		{270, 4, 2, "official"},
		{400, 4, 2, "official"},
	} {
		index, round, _, kind := voicePeriodAtTick(periods, tc.tick)
		if index != tc.index || round != tc.round || kind != tc.kind {
			t.Errorf("tick=%d: got (%d,%d,%q) want (%d,%d,%q)",
				tc.tick, index, round, kind, tc.index, tc.round, tc.kind)
		}
	}
}

func TestVoiceTurnsRespectOfficialAndUnscoredPhases(t *testing.T) {
	periods := []PhaseEvent{
		{Kind: "knife", Round: 1, StartTick: 100, EndTick: 180},
		{Kind: "official", Round: 1, StartTick: 200, EndTick: 450},
	}
	packets := []voicePacket{
		{Tick: 110, Seconds: 1.00, SteamID: 11, Client: 1, Team: "T", LifeState: "alive", Bytes: 12},
		{Tick: 210, Seconds: 2.00, SteamID: 11, Client: 1, Team: "T", LifeState: "alive", Bytes: 20},
		{Tick: 211, Seconds: 2.02, SteamID: 11, Client: 1, Team: "T", LifeState: "alive", Bytes: 25},
		{Tick: 212, Seconds: 2.03, SteamID: 0, Client: 2, Team: "unknown", LifeState: "unknown", Bytes: 30},
		{Tick: 213, Seconds: 2.04, SteamID: 0, Client: 3, Team: "unknown", LifeState: "unknown", Bytes: 31},
		{Tick: 250, Seconds: 3.00, SteamID: 11, Client: 1, Team: "T", LifeState: "dead", Bytes: 44},
		{Tick: 455, Seconds: 5.00, SteamID: 11, Client: 1, Team: "T", LifeState: "dead", Bytes: 4},
	}
	result := joinVoicePackets(packets, periods, 128)
	if len(result) != 6 {
		t.Fatalf("got %d turns, want 6: %+v", len(result), result)
	}
	for _, turn := range result {
		if turn.FirstPacketTick == 110 && turn.PeriodKind != "knife" {
			t.Errorf("knife turn attributed to %s", turn.PeriodKind)
		}
		if turn.FirstPacketTick == 210 {
			if turn.PeriodKind != "official" || turn.Round != 1 || turn.PacketCount != 2 ||
				turn.EncodedBytes != 45 || math.Abs(turn.SecondsFromPeriodStart-10.0/128) > 1e-8 {
				t.Errorf("official turn invalid: %+v", turn)
			}
		}
		if turn.FirstPacketTick == 455 && turn.PeriodIndex != -1 {
			t.Errorf("packet outside round misattributed: %+v", turn)
		}
	}
	if !reflect.DeepEqual(joinVoicePackets(packets, periods, 128), result) {
		t.Fatal("voice turns are not deterministic")
	}
	if got := joinVoicePackets(nil, periods, 128); got == nil || len(got) != 0 {
		t.Fatalf("empty turns should be JSON [], got %#v", got)
	}
}

func TestVoiceOptionsAndMissingDecoder(t *testing.T) {
	if _, err := (Options{Voice: VoiceMode("transcribe")}).normalized(); err == nil {
		t.Fatal("unsupported voice mode accepted")
	}
	normalized, err := (Options{}).normalized()
	if err != nil || normalized.Voice != VoiceOff {
		t.Fatalf("unexpected default voice mode: %+v %v", normalized, err)
	}
	if _, err := decodeDemoVoice(filepath.Join(t.TempDir(), "no-such-csgove"), "test.dem", t.TempDir(), VoiceSplitFull); err == nil {
		t.Fatal("missing decoder should fail")
	}
}

func TestVoiceManifestUsesNoTranscriptClaims(t *testing.T) {
	m := VoiceManifest{
		SchemaVersion: 1, Status: "no_voice_packets", AudioMode: VoiceSingleFull,
		Turns: []VoiceTurn{}, AudioFiles: []string{},
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if _, exists := out["transcript"]; exists {
		t.Fatal("voice index should not invent a speech transcript")
	}
	if !reflect.DeepEqual(out["turns"], []interface{}{}) {
		t.Fatalf("missing empty turns array: %s", raw)
	}
}

func TestVoiceFailureDoesNotReplacePublishedOutput(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "voice", "de_inferno")
	if err := os.MkdirAll(filepath.Join(parent, "match"), 0755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(parent, "match", "voice.json")
	if err := os.WriteFile(old, []byte("previous-good-output"), 0644); err != nil {
		t.Fatal(err)
	}
	stage, _, err := stageModeOutput(root, PlaybackMode("voice"), "de_inferno", "match")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(stage)
	saved, err := os.ReadFile(old)
	if err != nil || string(saved) != "previous-good-output" {
		t.Fatalf("published data changed before commit: %q %v", saved, err)
	}
}

func TestJoinVoicePacketsMergesTransientUnknownTeamFlicker(t *testing.T) {
	periods := []PhaseEvent{
		{Kind: "official", Round: 3, StartTick: 54176, EndTick: 56000},
	}
	packets := []voicePacket{
		{Tick: 54308, Seconds: 424.28, SteamID: 76561198828038868, Client: 10, Name: "SteelZKZ", Team: "unknown", LifeState: "alive", Bytes: 128},
		{Tick: 54356, Seconds: 424.65, SteamID: 76561198828038868, Client: 10, Name: "SteelZKZ", Team: "CT", LifeState: "alive", Bytes: 128},
		{Tick: 54364, Seconds: 424.71, SteamID: 76561198828038868, Client: 10, Name: "SteelZKZ", Team: "unknown", LifeState: "alive", Bytes: 128},
	}
	turns := joinVoicePackets(packets, periods, 128)
	if len(turns) != 1 {
		t.Fatalf("transient unknown team must merge into 1 continuous turn, got %d: %+v", len(turns), turns)
	}
	if turns[0].Team != "CT" || turns[0].PacketCount != 3 || turns[0].EncodedBytes != 384 {
		t.Fatalf("unexpected merged turn: %+v", turns[0])
	}
}

func TestSelectVoiceSpeakerPlayerPrefersActiveTeamSlot(t *testing.T) {
	const targetSteamID = uint64(76561198828038868)
	staleUnassigned := &democommon.Player{
		SteamID64:   targetSteamID,
		EntityID:    3,
		UserID:      12,
		Name:        "SteelZKZ",
		Team:        democommon.TeamUnassigned,
		IsConnected: false,
	}
	liveCT := &democommon.Player{
		SteamID64:   targetSteamID,
		EntityID:    11,
		UserID:      25,
		Name:        "SteelZKZ",
		Team:        democommon.TeamCounterTerrorists,
		IsConnected: true,
	}
	otherPlayer := &democommon.Player{
		SteamID64:   76561198000000001,
		EntityID:    1,
		UserID:      2,
		Name:        "Other",
		Team:        democommon.TeamTerrorists,
		IsConnected: true,
	}

	got := selectVoiceSpeakerPlayer([]*democommon.Player{otherPlayer, staleUnassigned, liveCT}, targetSteamID, 10)
	if got != liveCT {
		t.Fatalf("expected live CT slot %+v regardless of slice order, got %+v", liveCT, got)
	}
	gotReversed := selectVoiceSpeakerPlayer([]*democommon.Player{liveCT, staleUnassigned, otherPlayer}, targetSteamID, 10)
	if gotReversed != liveCT {
		t.Fatalf("expected live CT slot %+v when reversed, got %+v", liveCT, gotReversed)
	}
}
