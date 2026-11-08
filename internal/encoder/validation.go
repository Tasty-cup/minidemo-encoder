package encoder

import (
	"fmt"
	"math"
)

// ValidateFrames checks the invariants required before a frame stream is written.
// It deliberately does not alter frames: callers can choose a strict failure or
// an explicit degraded-output policy.
func ValidateFrames(player string, frames []FrameInfo) error {
	if player == "" {
		return fmt.Errorf("empty player name")
	}
	if len(frames) == 0 {
		return fmt.Errorf("%s: empty frame stream", player)
	}
	lastPosition := frameSourcePosition(frames[0])
	for i, frame := range frames {
		position := frameSourcePosition(frame)
		if math.IsNaN(position) || math.IsInf(position, 0) {
			return fmt.Errorf("%s: non-finite source position at frame %d", player, i)
		}
		if i > 0 && position <= lastPosition {
			return fmt.Errorf("%s: source position is not increasing at frame %d", player, i)
		}
		lastPosition = position
		values := make([]float32, 0, 23)
		values = append(values, frame.Origin[:]...)
		values = append(values, frame.ActualVelocity[:]...)
		values = append(values, frame.PredictedVelocity[:]...)
		values = append(values, frame.PredictedAngles[:]...)
		if frame.AdditionalFields&FIELDS_ORIGIN != 0 {
			values = append(values, frame.AtOrigin[:]...)
		}
		if frame.AdditionalFields&FIELDS_ANGLES != 0 {
			values = append(values, frame.AtAngles[:]...)
		}
		if frame.AdditionalFields&FIELDS_VELOCITY != 0 {
			values = append(values, frame.AtVelocity[:]...)
		}
		for _, value := range values {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return fmt.Errorf("%s: non-finite movement value at frame %d", player, i)
			}
		}
		if frame.AdditionalFields&^(FIELDS_ORIGIN|FIELDS_ANGLES|FIELDS_VELOCITY) != 0 {
			return fmt.Errorf("%s: unknown additional field flags at frame %d", player, i)
		}
	}
	return nil
}

func frameSourcePosition(frame FrameInfo) float64 {
	if frame.SourcePosition != 0 {
		return frame.SourcePosition
	}
	return float64(frame.SourceTick)
}
