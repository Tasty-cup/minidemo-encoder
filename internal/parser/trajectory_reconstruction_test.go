package parser

import (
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
			PredictedVelocity: [3]float32{speed, 0, 0},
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
	if frames[3].PlayerButtons&^movementButtonMask != IN_ATTACK || frames[3].CSWeaponID != 11 {
		t.Fatal("weapon/fire event modified during trajectory stabilization")
	}
	if frames[3].PlayerButtons&IN_FORWARD == 0 {
		t.Fatal("expected IN_FORWARD button synced with forward movement")
	}
	if frames[3].PredictedAngles != before[3].PredictedAngles ||
		frames[3].Origin[2] != before[3].Origin[2] ||
		frames[3].SourceTick != before[3].SourceTick {
		t.Fatal("pitch/yaw, altitude or event time modified")
	}
	for i := 1; i < len(frames); i++ {
		step := float64(frames[i].Origin[0] - frames[i-1].Origin[0])
		if step <= 0 || step > 2.0 {
			t.Fatalf("expected smooth monotonic steps in [0, 2], step at %d was %.3f", i, step)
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

func TestInterpolateFramesRepairsStalledSnapshotsAndPreservesCleanPaths(t *testing.T) {
	const name = "stale"
	oldNeed := needInterpolation
	oldButtons := buttonTickMap
	defer func() {
		needInterpolation = oldNeed
		buttonTickMap = oldButtons
		delete(encoder.PlayerFramesMap, name)
	}()
	buttonTickMap = map[TickPlayer]int32{}
	setupStalled := func() {
		encoder.PlayerFramesMap[name] = trajectoryFixture(
			[]float32{0, 1, 1, 1, 1, 7, 8, 9, 10, 11, 12, 13, 14}, 170)
	}
	// Native 128Hz HLTV demos can also hold entity origins; repair them too.
	setupStalled()
	needInterpolation = false
	interpolateFrames(name, 123, 128, 128)
	nativeRepairedX := encoder.PlayerFramesMap[name][3].Origin[0]
	if nativeRepairedX <= 1.5 {
		t.Fatalf("native HLTV held snapshot was not repaired: x=%.3f", nativeRepairedX)
	}
	// Continuous native paths must keep their positions intact while syncing inputs/WASD.
	encoder.PlayerFramesMap[name] = trajectoryFixture(
		[]float32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, 128)
	needInterpolation = false
	interpolateFrames(name, 123, 128, 128)
	for i, f := range encoder.PlayerFramesMap[name] {
		if f.Origin[0] != float32(i) {
			t.Fatalf("continuous position at %d mutated: %.3f", i, f.Origin[0])
		}
	}
	setupStalled()
	needInterpolation = true
	interpolateFrames(name, 123, 128, 128)
	gotvRepairedX := encoder.PlayerFramesMap[name][3].Origin[0]
	if gotvRepairedX <= 1.5 {
		t.Fatalf("interpolated GOTV held snapshot was not repaired: x=%.3f", gotvRepairedX)
	}
}

func TestCompactRedundantGOTVKeyframesRetainsPeriodicRecoveryAnchors(t *testing.T) {
	const count = 130
	frames := make([]encoder.FrameInfo, count)
	for i := range frames {
		frames[i] = encoder.FrameInfo{
			SourceTick: 100 + i, SourcePosition: float64(100 + i),
			Origin:           [3]float32{float32(i), 0, 0},
			ActualVelocity:   [3]float32{128, 0, 0},
			AdditionalFields: encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY,
		}
		frames[i].AtOrigin = frames[i].Origin
		frames[i].AtVelocity = frames[i].ActualVelocity
	}
	original := append([]encoder.FrameInfo(nil), frames...)
	removed := compactRedundantGOTVKeyframes(frames, 128)
	if removed != count-4 {
		t.Fatalf("expected first, half-second and final anchors, got removed=%d", removed)
	}
	for i := range frames {
		if frames[i].Origin != original[i].Origin ||
			frames[i].ActualVelocity != original[i].ActualVelocity ||
			frames[i].SourcePosition != original[i].SourcePosition {
			t.Fatalf("main kinematic frame was altered at index %d", i)
		}
		expected := i == 0 || i == 64 || i == 128 || i == 129
		if present := frames[i].AdditionalFields != 0; present != expected {
			t.Fatalf("unexpected optional keyframe at index %d, present=%v expected=%v", i, present, expected)
		}
	}
}

func TestCompactRedundantGOTVKeyframesRetainsEventsAndRealTeleport(t *testing.T) {
	frames := make([]encoder.FrameInfo, 30)
	for i := range frames {
		frames[i] = encoder.FrameInfo{
			SourceTick: 100 + i, SourcePosition: float64(100 + i),
			Origin:           [3]float32{float32(i), 0, 0},
			ActualVelocity:   [3]float32{128, 0, 0},
			AdditionalFields: encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY,
		}
		frames[i].AtOrigin = frames[i].Origin
		frames[i].AtVelocity = frames[i].ActualVelocity
	}
	frames[5].PlayerButtons = IN_ATTACK
	frames[8].PlayerButtons = IN_JUMP
	frames[11].PlayerButtons = IN_USE
	frames[14].PlayerButtons = IN_RELOAD
	frames[17].CSWeaponID = int32(CSWeapon_AK47)
	// Simulate a true map teleport: the guard must preserve both neighboring
	// anchors instead of accidentally hiding an abrupt correction.
	for i := 20; i < len(frames); i++ {
		frames[i].Origin[0] += 100
		frames[i].AtOrigin = frames[i].Origin
	}
	// Nonidentical explicit velocity is not a duplicate even if origin matches.
	frames[23].AtVelocity[0] = 172
	before := append([]encoder.FrameInfo(nil), frames...)
	removed := compactRedundantGOTVKeyframes(frames, 128)
	if removed == 0 {
		t.Fatal("expected ordinary redundant snapshots to be removed")
	}
	for _, i := range []int{0, 5, 8, 11, 14, 17, 19, 20, 23, 29} {
		if frames[i].AdditionalFields != encoder.FIELDS_ORIGIN|encoder.FIELDS_VELOCITY {
			t.Fatalf("meaningful keyframe %d unexpectedly dropped", i)
		}
	}
	for i := range frames {
		if frames[i].Origin != before[i].Origin || frames[i].ActualVelocity != before[i].ActualVelocity ||
			frames[i].PlayerButtons != before[i].PlayerButtons ||
			frames[i].CSWeaponID != before[i].CSWeaponID {
			t.Fatalf("primary REC gameplay fields changed at %d", i)
		}
	}
}

func TestCompactRedundantGOTVKeyframesNeverDropsDifferentOrAngularPayload(t *testing.T) {
	frames := make([]encoder.FrameInfo, 5)
	for i := range frames {
		frames[i].SourceTick = 100 + i
		frames[i].AdditionalFields = encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY
		frames[i].Origin = [3]float32{float32(i), 0, 0}
		frames[i].ActualVelocity = [3]float32{128, 0, 0}
		frames[i].AtOrigin = frames[i].Origin
		frames[i].AtVelocity = frames[i].ActualVelocity
	}
	frames[1].AtOrigin[0] += 1
	frames[2].AtVelocity[1] = 12
	frames[3].AdditionalFields |= encoder.FIELDS_ANGLES
	frames[3].AtAngles = [3]float32{10, 20, 0}
	before := append([]encoder.FrameInfo(nil), frames...)
	removed := compactRedundantGOTVKeyframes(frames, 128)
	if removed != 0 {
		t.Fatalf("must preserve non-identical keyframes and angular payloads, removed=%d", removed)
	}
	for i := range frames {
		if frames[i] != before[i] {
			t.Fatalf("semantic payload %d changed", i)
		}
	}
}

func TestCompactGOTVDoesNotRunForNativeRateFrames(t *testing.T) {
	const name = "native-keyframe-compat"
	originalNeed := needInterpolation
	originalButtons := buttonTickMap
	defer func() {
		needInterpolation = originalNeed
		buttonTickMap = originalButtons
		delete(encoder.PlayerFramesMap, name)
	}()
	buttonTickMap = map[TickPlayer]int32{}
	makeFrames := func() {
		frames := make([]encoder.FrameInfo, 9)
		for i := range frames {
			frames[i] = encoder.FrameInfo{
				SourceTick: 100 + i, SourcePosition: float64(100 + i),
				Origin: [3]float32{float32(i), 0, 0}, ActualVelocity: [3]float32{128, 0, 0},
				AdditionalFields: encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY,
			}
			frames[i].AtOrigin = frames[i].Origin
			frames[i].AtVelocity = frames[i].ActualVelocity
		}
		encoder.PlayerFramesMap[name] = frames
	}
	makeFrames()
	needInterpolation = false
	interpolateFrames(name, 123, 128, 128)
	for i, f := range encoder.PlayerFramesMap[name] {
		if f.AdditionalFields != encoder.FIELDS_ORIGIN|encoder.FIELDS_VELOCITY {
			t.Fatalf("native frame %d lost keyframe", i)
		}
	}
	makeFrames()
	needInterpolation = true
	interpolateFrames(name, 123, 128, 128)
	gotRemoved := 0
	for _, f := range encoder.PlayerFramesMap[name] {
		if f.AdditionalFields == 0 {
			gotRemoved++
		}
	}
	if gotRemoved < 3 {
		t.Fatalf("GOTV-only compaction did not remove duplicate keyframes, removed=%d", gotRemoved)
	}
}

func TestStabilizeGOTVBurstHeldFlatPosition(t *testing.T) {
	// GOTV position updates can be held and then delivered in 8-unit
	// bursts; the six-frame endpoint speed exceeds the normal 340u/s
	// limit even though the reported velocity stays around 200u/s.
	xs := []float32{-3, -2, -1, 0, 0, 0.5, 0, 0, 8.3, 16.6, 17.9, 19.4, 20.9, 22.3}
	frames := trajectoryFixture(xs, 200)
	frames[6].AdditionalFields = encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY
	frames[6].AtOrigin = frames[6].Origin
	frames[6].AtVelocity = frames[6].ActualVelocity
	before := append([]encoder.FrameInfo(nil), frames...)
	moved, inputs := stabilizeGOTVTrajectory(frames, 128)
	if moved == 0 || inputs == 0 {
		t.Fatalf("held flat GOTV burst not repaired: adjusted=%d inputs=%d", moved, inputs)
	}
	if frames[6].Origin[0] <= before[6].Origin[0]+0.4 {
		t.Fatalf("held rollback did not receive bounded forward correction: old=%v new=%v", before[6].Origin[0], frames[6].Origin[0])
	}
	if frames[6].AtOrigin != frames[6].Origin {
		t.Fatal("reconstructed additional keyframe must follow new position")
	}
	for i, f := range frames {
		if f.Origin[2] != before[i].Origin[2] ||
			f.PredictedAngles != before[i].PredictedAngles ||
			f.PlayerButtons&^movementButtonMask != before[i].PlayerButtons ||
			f.SourceTick != before[i].SourceTick {
			t.Fatalf("immutable game state changed at %d", i)
		}
		if i > 0 {
			step := float64(f.Origin[0] - frames[i-1].Origin[0])
			if step > 3.1 {
				t.Fatalf("residual burst jump left at %d: step=%.3f", i, step)
			}
		}
	}
}

func TestStabilizeGOTVBurstDoesNotRewriteNonflatOrUnrepeatedDiscontinuity(t *testing.T) {
	burst := []float32{-3, -2, -1, 0, 0, 0.5, 0, 0, 8.3, 16.6, 17.9, 19.4, 20.9, 22.3}
	for _, tc := range []struct {
		name     string
		button   int32
		slope    float32
		repeated bool
		reverse  bool
	}{
		{"airborne", IN_JUMP, 0, true, false},
		{"vertical change", 0, 1.0, true, false},
		{"single held frame", 0, 0, false, false},
		{"disagreeing velocity", 0, 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xs := append([]float32(nil), burst...)
			if !tc.repeated {
				xs[4] = 1.1
				xs[6] = 2.5
				xs[7] = 3.5
			}
			frames := trajectoryFixture(xs, 200)
			for i := range frames {
				frames[i].PlayerButtons = tc.button
				frames[i].Origin[2] += tc.slope * float32(i)
				if tc.reverse {
					frames[i].ActualVelocity[0] = -200
				}
			}
			before := append([]encoder.FrameInfo(nil), frames...)
			// The burst-specific rule is intentionally ineligible for each
			// protected condition. Normal smoothing may touch a plausible
			// continuous portion, but it must not alter the held center.
			stabilizeGOTVTrajectory(frames, 128)
			if frames[6].Origin != before[6].Origin {
				t.Fatalf("protected center modified: %v -> %v", before[6].Origin, frames[6].Origin)
			}
		})
	}
}
