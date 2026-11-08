package parser

import (
	"math"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

// GrenadeFireEvidence is taken from the demo's weapon_fire event. That event
// reports a completed throw, NOT the tick at which the player pressed attack.
// A DEMO does not provide the true usercmd hold duration. Rebuild a short,
// bounded primary-throw press followed by a release, without touching shots.
type grenadeFireEvidence struct {
	Tick     int
	WeaponID int32
}

// The recorded grenade must already have been selected before the fire event.
// Never issue a throw merely because one was present in inventory.
func reconstructGrenadeThrow(frames []encoder.FrameInfo, fireTick int, weaponID int32, tickRate float64) bool {
	if len(frames) < 3 || fireTick <= 0 || tickRate <= 0 ||
		weaponID == int32(CSWeapon_NONE) {
		return false
	}

	selectedWeapon := int32(CSWeapon_NONE)
	selectedAt := -1.0
	for _, frame := range frames {
		pos := frame.SourcePosition
		if pos == 0 && frame.SourceTick != 0 {
			pos = float64(frame.SourceTick)
		}
		if pos >= float64(fireTick) {
			break
		}
		if frame.CSWeaponID != int32(CSWeapon_NONE) {
			selectedWeapon = frame.CSWeaponID
			selectedAt = pos
		}
	}
	if selectedWeapon != weaponID || selectedAt < 0 {
		return false
	}

	// Never leave a grenade held if the record ends before a release frame.
	// Low-rate DEMOs may provide a first post-fire frame slightly after the
	// observed event; permit at most 60 ms of release-sample skew.
	releaseIndex := -1
	releaseDeadline := float64(fireTick) + math.Max(1, math.Ceil(tickRate*0.06))
	for i, frame := range frames {
		pos := frame.SourcePosition
		if pos == 0 && frame.SourceTick != 0 {
			pos = float64(frame.SourceTick)
		}
		if pos >= float64(fireTick) {
			if pos <= releaseDeadline {
				releaseIndex = i
			}
			break
		}
	}
	if releaseIndex < 0 {
		return false
	}

	// 0.18 seconds is a *playback synthesis*, not a claim about the precise
	// original hold duration. Keep it bounded and never press before equip.
	begin := math.Max(selectedAt, float64(fireTick)-math.Max(3, math.Round(tickRate*0.18)))

	pressed := 0
	for _, frame := range frames {
		pos := frame.SourcePosition
		if pos == 0 && frame.SourceTick != 0 {
			pos = float64(frame.SourceTick)
		}
		if pos >= begin && pos < float64(fireTick) {
			pressed++
		}
	}
	if pressed < 2 {
		return false
	}

	for i := range frames {
		pos := frames[i].SourcePosition
		if pos == 0 && frames[i].SourceTick != 0 {
			pos = float64(frames[i].SourceTick)
		}
		if pos >= begin && pos < float64(fireTick) {
			frames[i].PlayerButtons |= IN_ATTACK
		}
	}
	// Only the first possible release frame is cleared. A later rifle shot
	// is a different event and must retain its attack input.
	frames[releaseIndex].PlayerButtons &^= IN_ATTACK
	return true
}
