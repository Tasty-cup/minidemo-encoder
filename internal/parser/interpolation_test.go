package parser

import (
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

func TestInterpolateFramesUsesActualTickGap(t *testing.T) {
	const (
		playerName = "player"
		steamID    = uint64(1234)
	)

	buttonTickMap = make(map[TickPlayer]int32)
	encoder.PlayerFramesMap[playerName] = []encoder.FrameInfo{
		{
			SourceTick:        100,
			PersistentButtons: IN_DUCK,
			PlayerButtons:     IN_ATTACK | IN_DUCK,
			Origin:            [3]float32{0, 0, 0},
		},
		{
			SourceTick: 104,
			Origin:     [3]float32{40, 0, 0},
		},
	}

	interpolateFrames(playerName, steamID, 128.0, 128.0)
	frames := encoder.PlayerFramesMap[playerName]

	if len(frames) != 5 {
		t.Fatalf("expected 5 frames, got %d", len(frames))
	}

	for i, tick := range []int{100, 101, 102, 103, 104} {
		if frames[i].SourceTick != tick {
			t.Fatalf("frame %d: expected tick %d, got %d", i, tick, frames[i].SourceTick)
		}
	}

	if frames[1].PlayerButtons&IN_DUCK == 0 || frames[2].PlayerButtons&IN_DUCK == 0 || frames[3].PlayerButtons&IN_DUCK == 0 {
		t.Fatal("persistent duck state was not preserved across interpolated frames")
	}
	for i := 1; i <= 3; i++ {
		if frames[i].PlayerButtons&IN_ATTACK != 0 {
			t.Fatalf("transient attack button leaked into interpolated frame at tick %d", frames[i].SourceTick)
		}
	}
}

func TestInterpolateFramesRestoresEventOnMissingTick(t *testing.T) {
	const (
		playerName = "player"
		steamID    = uint64(5678)
	)

	buttonTickMap = map[TickPlayer]int32{
		{tick: 102, steamid: steamID}: IN_JUMP,
	}
	encoder.PlayerFramesMap[playerName] = []encoder.FrameInfo{
		{SourceTick: 100},
		{SourceTick: 104},
	}

	interpolateFrames(playerName, steamID, 128.0, 128.0)
	frames := encoder.PlayerFramesMap[playerName]

	for _, frame := range frames {
		if frame.SourceTick == 102 {
			if frame.PlayerButtons&IN_JUMP == 0 {
				t.Fatal("jump event was not restored on tick 102")
			}
			return
		}
	}

	t.Fatal("interpolated tick 102 not found")
}

func TestTrimFramesCreatesExactLateStartBoundary(t *testing.T) {
	const (
		playerName = "player"
		steamID    = uint64(9012)
	)

	buttonTickMap = map[TickPlayer]int32{
		{tick: 102, steamid: steamID}: IN_JUMP,
	}
	encoder.PlayerFramesMap[playerName] = []encoder.FrameInfo{
		{
			SourceTick:        100,
			PersistentButtons: IN_DUCK,
			PlayerButtons:     IN_DUCK,
			CSWeaponID:        7,
			Origin:            [3]float32{0, 0, 0},
		},
		{
			SourceTick: 104,
			Origin:     [3]float32{40, 0, 0},
		},
	}

	if !trimFramesFromTick(playerName, steamID, 102, 128.0) {
		t.Fatal("expected late-start trim to succeed")
	}

	frames := encoder.PlayerFramesMap[playerName]
	if len(frames) != 2 {
		t.Fatalf("expected boundary plus next source frame, got %d frames", len(frames))
	}
	if frames[0].SourceTick != 102 {
		t.Fatalf("expected exact boundary at tick 102, got %d", frames[0].SourceTick)
	}
	if frames[0].Origin[0] != 20 {
		t.Fatalf("expected interpolated X=20, got %.2f", frames[0].Origin[0])
	}
	if frames[0].PlayerButtons&IN_DUCK == 0 || frames[0].PlayerButtons&IN_JUMP == 0 {
		t.Fatal("boundary frame did not preserve persistent state and exact-tick event")
	}
	if frames[0].CSWeaponID != 7 {
		t.Fatalf("expected active weapon 7 at boundary, got %d", frames[0].CSWeaponID)
	}
}

func TestInterpolateFramesKeepsContinuousUseWithoutExtendingPickupUse(t *testing.T) {
	const (
		playerName = "player"
		steamID    = uint64(9999)
	)

	buttonTickMap = map[TickPlayer]int32{
		{tick: 101, steamid: steamID}: IN_USE,
	}
	encoder.PlayerFramesMap[playerName] = []encoder.FrameInfo{
		{SourceTick: 100},
		{
			SourceTick:        104,
			PersistentButtons: IN_USE,
			PlayerButtons:     IN_USE,
		},
	}

	interpolateFrames(playerName, steamID, 128.0, 128.0)
	frames := encoder.PlayerFramesMap[playerName]
	for _, frame := range frames {
		if frame.SourceTick >= 101 && frame.SourceTick <= 104 && frame.PlayerButtons&IN_USE == 0 {
			t.Fatalf("continuous use was released at tick %d", frame.SourceTick)
		}
	}

	buttonTickMap = map[TickPlayer]int32{
		{tick: 101, steamid: steamID}: IN_USE,
	}
	encoder.PlayerFramesMap[playerName] = []encoder.FrameInfo{
		{SourceTick: 100},
		{SourceTick: 104},
	}
	interpolateFrames(playerName, steamID, 128.0, 128.0)
	frames = encoder.PlayerFramesMap[playerName]
	for _, frame := range frames {
		if frame.SourceTick == 101 && frame.PlayerButtons&IN_USE == 0 {
			t.Fatal("pickup use was not restored on its exact tick")
		}
		if frame.SourceTick > 101 && frame.SourceTick < 104 && frame.PlayerButtons&IN_USE != 0 {
			t.Fatalf("pickup use leaked into tick %d", frame.SourceTick)
		}
	}
}
