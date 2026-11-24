package parser

import (
	"math"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

func TestAngleNormalizationAndLerpWrap(t *testing.T) {
	if got := normalizePitch(359.5); math.Abs(float64(got)-(-0.5)) > 1e-4 {
		t.Fatalf("pitch 359.5 -> %.4f, want -0.5", got)
	}
	if got := normalizePitch(270.0); got != -89.0 {
		t.Fatalf("pitch 270 -> %.2f, want -89.0", got)
	}
	if got := normalizePitch(100.0); got != 89.0 {
		t.Fatalf("pitch 100 -> %.2f, want 89.0", got)
	}
	if got := normalizeYaw(270.49); math.Abs(float64(got)-(-89.51)) > 1e-3 {
		t.Fatalf("yaw 270.49 -> %.4f, want -89.51", got)
	}
	if got := normalizeYaw(180.0); got != -180.0 {
		t.Fatalf("yaw 180 -> %.2f, want -180.0", got)
	}
	if got := normalizePitch(float32(math.NaN())); got != 0 {
		t.Fatalf("NaN pitch -> %v, want 0", got)
	}
	// Shortest-path interpolation across 359 -> 1 and -179 -> 179
	if got := lerpAngle(358, 2, 0.5); math.Abs(float64(got)) > 1e-3 {
		t.Fatalf("lerpAngle(358, 2, 0.5) = %.3f, want 0", got)
	}
	if got := lerpAngle(179, -179, 0.5); math.Abs(math.Abs(float64(got))-180) > 1e-3 {
		t.Fatalf("lerpAngle(179, -179, 0.5) = %.3f, want ±180", got)
	}
}

func TestTrimFramesInheritsWeaponOnExactStartTick(t *testing.T) {
	const name = "pregame-exact"
	oldButtons := buttonTickMap
	defer func() {
		buttonTickMap = oldButtons
		delete(encoder.PlayerFramesMap, name)
	}()
	buttonTickMap = map[TickPlayer]int32{}
	encoder.PlayerFramesMap[name] = []encoder.FrameInfo{
		{
			SourceTick:      100,
			CSWeaponID:      int32(CSWeapon_AK47),
			PredictedAngles: [2]float32{359.0, 270.0},
		},
		{
			SourceTick:      102,
			CSWeaponID:      int32(CSWeapon_NONE), // weapon unchanged since tick 100
			PredictedAngles: [2]float32{358.0, 275.0},
		},
	}

	if !trimFramesFromTick(name, 1, 102, 128.0) {
		t.Fatal("expected exact startTick trim to succeed")
	}
	got := encoder.PlayerFramesMap[name]
	if len(got) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(got))
	}
	if got[0].CSWeaponID != int32(CSWeapon_AK47) {
		t.Fatalf("expected AK47 inherited at PreGame start frame, got weapon %d", got[0].CSWeaponID)
	}
	if got[0].PredictedAngles[0] >= 0 || got[0].PredictedAngles[1] >= 0 {
		t.Fatalf("expected normalized negative pitch/yaw, got %v", got[0].PredictedAngles)
	}
}

func TestStepSniperScopeStateTransitions(t *testing.T) {
	playerScopeStates = make(map[string]sniperScopeState)
	const player = "awper"
	const awpID int64 = 1001

	// Initial draw unscoped -> no IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 0, false, 100, 128, 0); b != 0 {
		t.Fatalf("initial draw should not inject attack2, got %#x", b)
	}
	// Manual zoom 0 -> 1 -> IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 1, false, 110, 128, 0); b != IN_ATTACK2 {
		t.Fatalf("manual 0->1 zoom must inject IN_ATTACK2, got %#x", b)
	}
	// Manual double zoom 1 -> 2 -> IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 2, false, 120, 128, 0); b != IN_ATTACK2 {
		t.Fatalf("manual 1->2 zoom must inject IN_ATTACK2, got %#x", b)
	}
	// Fire while zoomed: zoom drops 2->0 with m_bResumeZoom=true -> must NOT inject IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 0, true, 130, 128, IN_ATTACK); b != 0 {
		t.Fatalf("shot auto-unscope must not inject IN_ATTACK2, got %#x", b)
	}
	// Auto-rescope after bolt cycle (186 ticks = 1.45s): zoom returns 0->2 -> must NOT inject IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 2, false, 316, 128, 0); b != 0 {
		t.Fatalf("post-bolt auto-rescope must not inject IN_ATTACK2, got %#x", b)
	}
	// Quick-switch away to knife while scoped -> resets state cleanly
	if b := stepSniperScopeState(player, 0, false, false, 0, false, 320, 128, 0); b != 0 {
		t.Fatalf("non-sniper switch must not inject attack2, got %#x", b)
	}
	// Draw AWP back unscoped -> must NOT emit stale IN_ATTACK2
	if b := stepSniperScopeState(player, awpID, true, true, 0, false, 340, 128, 0); b != 0 {
		t.Fatalf("re-equipping unscoped AWP leaked prior scope state: %#x", b)
	}
	// Manual zoom in then manual unscope without firing -> IN_ATTACK2 both times
	if b := stepSniperScopeState(player, awpID, true, true, 1, false, 360, 128, 0); b != IN_ATTACK2 {
		t.Fatalf("manual scope after re-equip failed: %#x", b)
	}
	if b := stepSniperScopeState(player, awpID, true, true, 0, false, 380, 128, 0); b != IN_ATTACK2 {
		t.Fatalf("manual unscope must inject IN_ATTACK2: %#x", b)
	}
}

func TestLadderMoveInputFollowsLookDirection(t *testing.T) {
	frames := []encoder.FrameInfo{
		{
			SourceTick:      10,
			OnLadder:        true,
			ActualVelocity:  [3]float32{0, 0, 200},
			PredictedAngles: [2]float32{-45, 0}, // looking up
		},
		{
			SourceTick:      11,
			OnLadder:        true,
			ActualVelocity:  [3]float32{0, 0, 200},
			PredictedAngles: [2]float32{45, 0}, // looking down while ascending (backing up)
		},
	}
	reconstructMoveInputs(frames, 128)
	if frames[0].PredictedVelocity[0] != csLadderMoveSpeed || frames[0].PlayerButtons&IN_FORWARD == 0 {
		t.Fatalf("expected +200/IN_FORWARD climbing up while looking up, got %v %#x", frames[0].PredictedVelocity, frames[0].PlayerButtons)
	}
	if frames[1].PredictedVelocity[0] != -csLadderMoveSpeed || frames[1].PlayerButtons&IN_BACK == 0 {
		t.Fatalf("expected -200/IN_BACK climbing up while looking down, got %v %#x", frames[1].PredictedVelocity, frames[1].PlayerButtons)
	}
}

func TestStabilizeGOTVRepairsFrozenRampBurstPreservingZeroVelZ(t *testing.T) {
	// Models a native 128Hz HLTV stall moving up a ramp/stairs where X,Y,Z freeze
	// for 4 ticks and snap (+14u X, +6u Z) while ActualVelocity[2] stays 0.
	frames := make([]encoder.FrameInfo, 10)
	for i := range frames {
		frames[i] = encoder.FrameInfo{
			SourceTick:     100 + i,
			SourcePosition: float64(100 + i),
			ActualVelocity: [3]float32{220, 0, 0},
		}
	}
	xs := []float32{0, 2, 4, 4, 4, 4, 4, 15, 17, 19}
	zs := []float32{0, 0, 0, 0, 0, 0, 0, 6, 6, 6}
	for i := range frames {
		frames[i].Origin = [3]float32{xs[i], 0, zs[i]}
	}

	moved, _ := stabilizeGOTVTrajectory(frames, 128)
	if moved == 0 {
		t.Fatal("expected 3D frozen HLTV stall to be reconstructed")
	}
	for i := 1; i < len(frames); i++ {
		if step := frames[i].Origin[0] - frames[i-1].Origin[0]; step <= 0 || step > 3.0 {
			t.Fatalf("bad X progression at %d: step=%.2f", i, step)
		}
		if stepZ := frames[i].Origin[2] - frames[i-1].Origin[2]; stepZ < 0 || stepZ > 2.0 {
			t.Fatalf("bad Z progression at %d: stepZ=%.2f", i, stepZ)
		}
		if frames[i].ActualVelocity[2] != 0 {
			t.Fatalf("expected ActualVelocity[2]==0 preserved, got %.2f", frames[i].ActualVelocity[2])
		}
	}
}

func TestStabilizeGOTVDelayedCatchupSpanAfterStall(t *testing.T) {
	// Models real HLTV behavior where a stall (ticks 2..6) resumes briefly at normal
	// offset steps (ticks 7..10) before firing a compensating catchup burst (ticks 11..12).
	xs := []float32{0, 1.87, 1.87, 1.87, 1.87, 1.87, 1.87, 2.81, 4.68, 6.55, 8.42, 22.48, 36.54, 38.41, 40.28}
	frames := make([]encoder.FrameInfo, len(xs))
	for i, x := range xs {
		frames[i] = encoder.FrameInfo{
			SourceTick:     100 + i,
			SourcePosition: float64(100 + i),
			Origin:         [3]float32{x, 0, 0},
			ActualVelocity: [3]float32{240, 0, 0},
		}
	}

	moved, _ := stabilizeGOTVTrajectory(frames, 128)
	if moved == 0 {
		t.Fatal("expected delayed catchup span to be repaired")
	}
	for i := 1; i < len(frames); i++ {
		if step := frames[i].Origin[0] - frames[i-1].Origin[0]; step <= 1.0 || step > 4.0 {
			t.Fatalf("expected smooth continuous step across delayed span at %d, got %.2f", i, step)
		}
		if spd := frames[i].ActualVelocity[0]; spd < 180 || spd > 425 {
			t.Fatalf("expected physical velocity across repaired span at %d, got %.1f", i, spd)
		}
	}
}

func TestSolveStepMoveInputAvoidsBackwardsChatterDuringMildInterpDecel(t *testing.T) {
	// Linear GOTV interpolation across mild deceleration can lag 1-2 u/s below
	// Source friction (250 -> 238 vs vFric 239.84). This must never emit IN_BACK.
	frames := []encoder.FrameInfo{
		{SourceTick: 100, ActualVelocity: [3]float32{250, 0, 0}},
		{SourceTick: 101, ActualVelocity: [3]float32{238, 0, 0}},
		{SourceTick: 102, ActualVelocity: [3]float32{226, 0, 0}},
	}
	reconstructMoveInputs(frames, 128)
	for i := 0; i < 2; i++ {
		if frames[i].PlayerButtons&IN_BACK != 0 || frames[i].PredictedVelocity[0] < 0 {
			t.Fatalf("frame %d triggered bogus counter-strafe chatter: fwd=%.2f btns=%#x",
				i, frames[i].PredictedVelocity[0], frames[i].PlayerButtons)
		}
	}
}

func TestStabilizeGOTVPreservesSlowCrouchWalkWithoutBurst(t *testing.T) {
	// Real 70 u/s crouch-walk moves ~0.55 u/tick (< 0.6) smoothly without any freeze burst.
	frames := make([]encoder.FrameInfo, 8)
	for i := range frames {
		frames[i] = encoder.FrameInfo{
			SourceTick:        100 + i,
			SourcePosition:    float64(100 + i),
			PersistentButtons: IN_DUCK,
			Origin:            [3]float32{float32(i) * 0.55, float32(i) * 0.1, 0},
			ActualVelocity:    [3]float32{70.4, 12.8, 0},
		}
	}
	moved, _ := stabilizeGOTVTrajectory(frames, 128)
	if moved != 0 {
		t.Fatalf("slow crouch-walk without burst was falsely rewritten: moved=%d", moved)
	}
}

func TestInterpolateFramesCoalescesZeroGapFrames(t *testing.T) {
	const name = "zero-gap-test"
	const steamID = uint64(99901)
	oldNeed := needInterpolation
	oldButtons := buttonTickMap
	defer func() {
		needInterpolation = oldNeed
		buttonTickMap = oldButtons
		delete(encoder.PlayerFramesMap, name)
	}()
	needInterpolation = false
	buttonTickMap = map[TickPlayer]int32{}
	encoder.PlayerFramesMap[name] = []encoder.FrameInfo{
		{SourceTick: 10, SourcePosition: 10, ActualVelocity: [3]float32{200, 0, 0}},
		{SourceTick: 10, SourcePosition: 10, PlayerButtons: IN_ATTACK, CSWeaponID: int32(CSWeapon_AK47), ActualVelocity: [3]float32{200, 0, 0}},
		{SourceTick: 11, SourcePosition: 11, ActualVelocity: [3]float32{200, 0, 0}},
	}
	interpolateFrames(name, steamID, 128, 128)
	got := encoder.PlayerFramesMap[name]
	if len(got) != 2 {
		t.Fatalf("expected 2 merged frames, got %d", len(got))
	}
	if got[0].PlayerButtons&IN_ATTACK == 0 || got[0].CSWeaponID != int32(CSWeapon_AK47) {
		t.Fatalf("zero-gap merge lost attack/weapon state: %+v", got[0])
	}
}

func TestHorizontalLookLadderUsesVerticalVelocity(t *testing.T) {
	frames := []encoder.FrameInfo{
		{
			SourceTick:      20,
			OnLadder:        true,
			ActualVelocity:  [3]float32{25, 0, 180},
			PredictedAngles: [2]float32{2, 0},
		},
		{
			SourceTick:      21,
			OnLadder:        true,
			ActualVelocity:  [3]float32{25, 0, -180},
			PredictedAngles: [2]float32{2, 0},
		},
	}
	reconstructMoveInputs(frames, 128)
	if frames[0].PredictedVelocity[0] != csLadderMoveSpeed || frames[0].PlayerButtons&IN_FORWARD == 0 {
		t.Fatalf("expected +200 climb up while looking horizontal, got %.1f %#x", frames[0].PredictedVelocity[0], frames[0].PlayerButtons)
	}
	if frames[1].PredictedVelocity[0] != -csLadderMoveSpeed || frames[1].PlayerButtons&IN_BACK == 0 {
		t.Fatalf("expected -200 climb down while looking horizontal, got %.1f %#x", frames[1].PredictedVelocity[0], frames[1].PlayerButtons)
	}
}


