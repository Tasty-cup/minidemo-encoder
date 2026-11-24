package parser

import (
	"math"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

func TestWorldVelocityToMoveInputRespectsWalkingCrouchingCap(t *testing.T) {
	for _, test := range []struct {
		name    string
		speed   float64
		buttons int32
		min     float64
		max     float64
	}{
		{"ordinary steady", 250, 0, 249.5, 250.5},
		{"ordinary slow unchanged", 112, 0, 111.5, 112.5},
		{"walk steady without double reduction", 112, IN_SPEED, 111.5, 112.5},
		{"crouch steady undoes 0.34 crop", 73, IN_DUCK, 214.0, 215.5},
		{"walk and crouch use crouch crop", 73, IN_SPEED | IN_DUCK, 214.0, 215.5},
		{"stationary crouch", 0, IN_DUCK, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			forward, right := worldVelocityToMoveInput(test.speed, 0, 0, test.buttons)
			if right != 0 || float64(forward) < test.min || float64(forward) > test.max {
				t.Fatalf("for speed %.1f and buttons %#x: got (%.2f, %.2f), expected forward %.1f..%.1f",
					test.speed, test.buttons, forward, right, test.min, test.max)
			}
		})
	}
}

func TestWorldVelocityToMoveInputDirectionRemainsCorrect(t *testing.T) {
	fwd, side := worldVelocityToMoveInput(0, 115, 90, IN_SPEED)
	if math.Abs(float64(fwd)-115) > 0.01 || math.Abs(float64(side)) > 0.001 {
		t.Fatalf("rotated walking direction incorrect: %.3f %.3f", fwd, side)
	}
	fwd, side = worldVelocityToMoveInput(100, 0, 90, IN_SPEED)
	if math.Abs(float64(fwd)) > 0.001 || math.Abs(float64(side)-100) > 0.01 {
		t.Fatalf("walking side direction incorrect: %.3f %.3f", fwd, side)
	}
}

// demoinfocs defines ViewDirectionX as yaw and ViewDirectionY as pitch.
// The replay angle array is [pitch, yaw]; movement input must use the
// SECOND recorded angle. Mixing them sends bots in almost random directions.
func TestWorldVelocityToMoveInputUsesDemoYawNotPitch(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		worldX, worldY, pitch, yaw float64
		forward, right             float64
	}{
		{"north while looking north", 0, 250, 0, 90, 250, 0},
		{"east while looking north", 250, 0, 30, 90, 0, 250},
		{"west while looking south", -250, 0, 20, 180, 250, 0},
		{"south while looking east", 0, -250, -40, 0, 0, 250},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fwd, side := worldVelocityToMoveInput(tc.worldX, tc.worldY, tc.yaw, 0)
			if math.Abs(float64(fwd)-tc.forward) > 0.01 || math.Abs(float64(side)-tc.right) > 0.01 {
				t.Fatalf("world=(%v,%v), pitch=%v yaw=%v got=(%v,%v) want=(%v,%v)",
					tc.worldX, tc.worldY, tc.pitch, tc.yaw, fwd, side, tc.forward, tc.right)
			}
		})
	}
}

func TestWorldVelocityToMoveInputWithPartialDuckCrop(t *testing.T) {
	fwd, side := worldVelocityToMoveInputWithCrop(100, 0, 0, IN_DUCK, 0.5)
	if side != 0 || math.Abs(float64(fwd)-200) > 0.05 {
		t.Fatalf("expected 100/0.5=200 forward, got (%.2f, %.2f)", fwd, side)
	}
	fwd, side = worldVelocityToMoveInputWithCrop(100, 0, 0, IN_DUCK, 1.0)
	if side != 0 || math.Abs(float64(fwd)-100) > 0.05 {
		t.Fatalf("expected uncropped start of crouch 100, got (%.2f, %.2f)", fwd, side)
	}
}

func TestReconstructMoveInputsInverseSourcePhysics(t *testing.T) {
	frames := []encoder.FrameInfo{
		// 0->1: Accelerating from 17.8 to 25.1 (~245.5 u/s forward)
		{SourceTick: 100, ActualVelocity: [3]float32{17.8, 0, 0}},
		{SourceTick: 101, ActualVelocity: [3]float32{25.1, 0, 0}},
		// 1->2: Coasting under friction from 200 -> 191.875 (keys released)
		{SourceTick: 102, ActualVelocity: [3]float32{200, 0, 0}},
		{SourceTick: 103, ActualVelocity: [3]float32{191.875, 0, 0}},
		// 3->4: Counter-strafing from +200 -> +182 (pressing back)
		{SourceTick: 104, ActualVelocity: [3]float32{200, 0, 0}},
		{SourceTick: 105, ActualVelocity: [3]float32{182, 0, 0}},
	}
	reconstructMoveInputs(frames, 128)

	if frames[0].PredictedVelocity[0] < 235 || frames[0].PredictedVelocity[0] > 260 {
		t.Fatalf("expected ~245 accel forwardmove, got %.2f", frames[0].PredictedVelocity[0])
	}
	if frames[0].PlayerButtons&IN_FORWARD == 0 {
		t.Fatal("expected IN_FORWARD on accelerating frame")
	}

	if math.Abs(float64(frames[2].PredictedVelocity[0])) > 1 || frames[2].PlayerButtons&movementButtonMask != 0 {
		t.Fatalf("expected zero input while friction coasting, got fwd=%.2f btns=%#x",
			frames[2].PredictedVelocity[0], frames[2].PlayerButtons)
	}

	if frames[4].PredictedVelocity[0] > -210 || frames[4].PredictedVelocity[0] < -250 {
		t.Fatalf("expected ~-230 counter-strafe forwardmove, got %.2f", frames[4].PredictedVelocity[0])
	}
	if frames[4].PlayerButtons&IN_BACK == 0 || frames[4].PlayerButtons&IN_FORWARD != 0 {
		t.Fatalf("expected IN_BACK on counter-strafe, got %#x", frames[4].PlayerButtons)
	}
}
