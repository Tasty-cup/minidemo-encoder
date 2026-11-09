package parser

import (
	"math"
	"testing"
)

func TestWorldVelocityToMoveInputRespectsWalkingCrouchingCap(t *testing.T) {
	for _, test := range []struct {
		name    string
		speed   float64
		buttons int32
		min     float64
		max     float64
	}{
		{"ordinary steady", 250, 0, 449, 451},
		{"ordinary slow unchanged", 112, 0, 200, 204},
		{"walk steady without double reduction", 112, IN_SPEED, 420, 450},
		{"crouch steady without double reduction", 73, IN_DUCK, 370, 450},
		{"walk and crouch use crouch cap", 73, IN_SPEED | IN_DUCK, 370, 450},
		{"stationary crouch", 0, IN_DUCK, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			forward, right := worldVelocityToMoveInput(test.speed, 0, 0, test.buttons)
			if right != 0 || float64(forward) < test.min || float64(forward) > test.max {
				t.Fatalf("for speed %.1f and buttons %#x: got (%.2f, %.2f), expected forward %.0f..%.0f", test.speed, test.buttons, forward, right, test.min, test.max)
			}
		})
	}
}

func TestWorldVelocityToMoveInputDirectionRemainsCorrect(t *testing.T) {
	fwd, side := worldVelocityToMoveInput(0, 115, 90, IN_SPEED)
	if fwd < 449 || math.Abs(float64(side)) > 0.001 {
		t.Fatalf("rotated walking direction changed: %.3f %.3f", fwd, side)
	}
	fwd, side = worldVelocityToMoveInput(100, 0, 90, IN_SPEED)
	if math.Abs(float64(fwd)) > 0.001 || side < 390 {
		t.Fatalf("walking side direction changed: %.3f %.3f", fwd, side)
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
		{"north while looking north", 0, 250, 0, 90, 450, 0},
		{"east while looking north", 250, 0, 30, 90, 0, 450},
		{"west while looking south", -250, 0, 20, 180, 450, 0},
		{"south while looking east", 0, -250, -40, 0, 0, 450},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fwd, side := worldVelocityToMoveInput(tc.worldX, tc.worldY, tc.yaw, 0)
			if math.Abs(float64(fwd)-tc.forward) > 0.01 || math.Abs(float64(side)-tc.right) > 0.01 {
				t.Fatalf("world=(%v,%v), pitch=%v yaw=%v got=(%v,%v) want=(%v,%v)", tc.worldX, tc.worldY, tc.pitch, tc.yaw, fwd, side, tc.forward, tc.right)
			}
		})
	}
}
