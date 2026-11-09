package parser

import (
	"math"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

func trajectoryFixture(xs []float32, speed float32) []encoder.FrameInfo {
	frames := make([]encoder.FrameInfo, len(xs))
	for i, x := range xs {
		frames[i] = encoder.FrameInfo{
			SourceTick: 100 + i, SourcePosition: float64(100 + i),
			Origin:            [3]float32{x, 10, 64},
			ActualVelocity:    [3]float32{speed, 0, 0},
			PredictedVelocity: [3]float32{speed * 450 / 250, 0, 0},
			PredictedAngles:   [2]float32{0, 0},
		}
	}
	return frames
}

func TestStabilizeGOTVHeldPositionReconstructsMotionAndKeyframes(t *testing.T) {
	xs := []float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}
	frames := trajectoryFixture(xs, 170)
	frames[3].AdditionalFields = encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY
	frames[3].AtOrigin = frames[3].Origin
	frames[3].AtVelocity = frames[3].ActualVelocity
	frames[3].CSWeaponID = 11
	frames[3].PlayerButtons = IN_ATTACK
	before := append([]encoder.FrameInfo(nil), frames...)
	moved, cmds := stabilizeGOTVTrajectory(frames, 128)
	if moved == 0 || cmds == 0 {
		t.Fatalf("held snapshot not repaired: moved=%d cmds=%d", moved, cmds)
	}
	if frames[3].Origin[0] <= before[3].Origin[0] {
		t.Fatalf("stale location was not advanced: %.3f", frames[3].Origin[0])
	}
	if frames[3].AtOrigin != frames[3].Origin {
		t.Fatal("explicit correction keyframe must track smoothed origin")
	}
	if frames[3].PlayerButtons != IN_ATTACK || frames[3].CSWeaponID != 11 {
		t.Fatal("weapon/fire event modified during trajectory stabilization")
	}
	if frames[3].PredictedAngles != before[3].PredictedAngles ||
		frames[3].Origin[2] != before[3].Origin[2] ||
		frames[3].SourceTick != before[3].SourceTick {
		t.Fatal("pitch/yaw, altitude or event time modified")
	}
	for i := range frames {
		if d := math.Abs(float64(frames[i].Origin[0] - before[i].Origin[0])); d > 3.001 {
			t.Fatalf("position at %d moved too far: %.3f", i, d)
		}
	}
}

func TestStabilizeGOTVPreservesSteadyAndStationaryPlayback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		xs    []float32
		speed float32
	}{
		{"constant rate", []float32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, 128},
		{"stationary", []float32{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := trajectoryFixture(tc.xs, tc.speed)
			before := append([]encoder.FrameInfo(nil), frames...)
			n, m := stabilizeGOTVTrajectory(frames, 128)
			if n != 0 || m != 0 {
				t.Fatalf("unexpected adjustments %d/%d", n, m)
			}
			for i := range frames {
				if frames[i] != before[i] {
					t.Fatalf("steady frame %d changed", i)
				}
			}
		})
	}
}

func TestStabilizeGOTVSkipsTeleportsJumpAndVerticalMotion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		xs       []float32
		vertical bool
		buttons  int32
	}{
		{"actual teleport", []float32{0, 1, 1, 1, 1, 60, 61, 62, 63, 64, 65, 66, 67}, false, 0},
		{"jump", []float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}, false, IN_JUMP},
		{"use", []float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}, false, IN_USE},
		{"staircase", []float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := trajectoryFixture(tc.xs, 170)
			for i := range frames {
				frames[i].PlayerButtons = tc.buttons
				if tc.vertical {
					frames[i].Origin[2] += float32(i)
				}
			}
			before := append([]encoder.FrameInfo(nil), frames...)
			n, m := stabilizeGOTVTrajectory(frames, 128)
			if n != 0 || m != 0 {
				t.Fatalf("must preserve explicit scenario, adjusted %d/%d", n, m)
			}
			for i := range frames {
				if frames[i] != before[i] {
					t.Fatalf("protected frame %d mutated", i)
				}
			}
		})
	}
}

func TestStabilizeGOTVDoesNotReapplyWhenNoRecords(t *testing.T) {
	for _, frames := range [][]encoder.FrameInfo{nil, {{SourceTick: 1}}} {
		x, y := stabilizeGOTVTrajectory(frames, 0)
		if x != 0 || y != 0 {
			t.Fatal("invalid tickrate should be no-op")
		}
	}
}

func TestInterpolateFramesUsesStabilizationOnlyForUpsampledGOTV(t *testing.T) {
	const name = "stale"
	oldNeed := needInterpolation
	oldButtons := buttonTickMap
	defer func() {
		needInterpolation = oldNeed
		buttonTickMap = oldButtons
		delete(encoder.PlayerFramesMap, name)
	}()
	buttonTickMap = map[TickPlayer]int32{}
	setup := func() {
		encoder.PlayerFramesMap[name] = trajectoryFixture(
			[]float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}, 170)
	}
	setup()
	needInterpolation = false
	interpolateFrames(name, 123, 128, 128)
	oldX := encoder.PlayerFramesMap[name][3].Origin[0]
	setup()
	needInterpolation = true
	interpolateFrames(name, 123, 128, 128)
	newX := encoder.PlayerFramesMap[name][3].Origin[0]
	if newX <= oldX {
		t.Fatalf("interpolated GOTV should be smoothed, native-rate must remain unchanged: %v <= %v", newX, oldX)
	}
}
