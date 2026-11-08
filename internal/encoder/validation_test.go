package encoder

import (
	"encoding/binary"
	"math"
	"testing"
)

func validTestFrames() []FrameInfo {
	return []FrameInfo{{SourceTick: 10}, {SourceTick: 11}}
}

func TestValidateFrames(t *testing.T) {
	if err := ValidateFrames("bot", validTestFrames()); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		frames []FrameInfo
	}{
		{"empty", nil},
		{"duplicate tick", []FrameInfo{{SourceTick: 1}, {SourceTick: 1}}},
		{"nan", []FrameInfo{{SourceTick: 1, Origin: [3]float32{float32(math.NaN()), 0, 0}}}},
		{"unknown flags", []FrameInfo{{SourceTick: 1, AdditionalFields: 1 << 7}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateFrames("bot", tc.frames); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestPreGameHeaderMatchesFirstSurvivingFrame(t *testing.T) {
	const name = "boundary"
	Reset()
	InitPlayer(FrameInitInfo{PlayerName: name, Position: [3]float32{0, 0, 0}})
	SetInitialFrame(name, FrameInfo{Origin: [3]float32{123, 456, 789}, PredictedAngles: [2]float32{30, -15}})
	buffer := bufMap[name].Bytes()
	positionOffset := 4 + 1 + 4 + 1 + len(name)
	if got := math.Float32frombits(binary.LittleEndian.Uint32(buffer[positionOffset:])); got != 123 {
		t.Fatalf("header position is %v, expected trimmed first frame X=123", got)
	}
	Reset()
}

func TestUnsafePlayerFileNamesAreRejected(t *testing.T) {
	for _, name := range []string{"../escape", "a/b", "a\\b", "CON", "prn.txt", "bad:name", "trailing."} {
		if err := validateFilePlayerName(name); err == nil {
			t.Errorf("unsafe player name %q accepted", name)
		}
	}
	if err := validateFilePlayerName("合法名字"); err != nil {
		t.Fatal(err)
	}
}
