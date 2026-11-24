package parser

import (
	"math"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

const (
	csSvFriction      = 5.2
	csSvStopspeed     = 80.0
	csSvAccelerate    = 5.5
	csMaxGroundWish   = 265.0
	csAirStrafeSpeed  = 250.0
	csLadderMoveSpeed = 200.0
)

type frozenSpan struct {
	start    int
	lastHeld int
	end      int
}

// stabilizeGOTVTrajectory repairs HLTV/GOTV entity snapshot stalls where the
// server stops updating a moving player's networked origin for 2+ ticks and
// later delivers the accumulated displacement in a burst. Only stalled runs whose
// total displacement agrees with the recorded velocity are reconstructed; true
// map teleports, jump/use discontinuities and active vertical stair climbs are
// left untouched.
func stabilizeGOTVTrajectory(frames []encoder.FrameInfo, tickRate float64) (int, int) {
	if len(frames) < 4 || tickRate <= 0 {
		return 0, 0
	}

	touched := make([]bool, len(frames))
	adjusted := 0

	for i := 0; i < len(frames)-2; {
		span, ok := detectFrozenSpan(frames, i, tickRate)
		if !ok {
			i++
			continue
		}
		if applyFrozenSpan(frames, span, tickRate, touched) {
			adjusted += span.end - span.start - 1
			i = span.end
			continue
		}
		i++
	}

	if adjusted == 0 {
		return 0, 0
	}

	inputs := 0
	for i := range frames {
		lo := maxInt(0, i-1)
		hi := minInt(len(frames)-1, i+1)
		changedNeighbor := false
		for k := lo; k <= hi; k++ {
			if touched[k] {
				changedNeighbor = true
				break
			}
		}
		if !changedNeighbor {
			continue
		}
		reconstructFrameMoveInput(frames, i, tickRate)
		inputs++
	}
	return adjusted, inputs
}

func detectFrozenSpan(frames []encoder.FrameInfo, start int, tickRate float64) (frozenSpan, bool) {
	const (
		minSpeed          = 40.0
		maxStallStep      = 0.6
		maxStallDrift     = 0.6
		maxStallZDelta    = 0.25
		minHeldTicks      = 1.99
		maxSearchFrames   = 28
		maxSpanTotalTicks = 36.0
		maxSpanSpeed      = 425.0
		maxVerticalSpan   = 32.0
		minDirAgreement   = 0.3
	)

	// Allow takeoff frame `start` to carry IN_JUMP if HLTV froze immediately
	// after takeoff, but abort if IN_JUMP/IN_USE persists into held frames.
	if frames[start].PlayerButtons&IN_USE != 0 ||
		(start+1 < len(frames) && frames[start+1].PlayerButtons&(IN_JUMP|IN_USE) != 0) {
		return frozenSpan{}, false
	}
	startSpeed := frameHorizSpeed(frames[start])
	if startSpeed < minSpeed {
		return frozenSpan{}, false
	}

	lastHeld := start
	minZ, maxZ := float64(frames[start].Origin[2]), float64(frames[start].Origin[2])
	maxStepInHeld := 0.0
	for lastHeld+1 < len(frames) {
		next := lastHeld + 1
		if frames[next].PlayerButtons&(IN_JUMP|IN_USE) != 0 {
			break
		}
		if frameSourceGap(frames[lastHeld], frames[next]) <= 0 {
			break
		}
		if frameHorizSpeed(frames[next]) < minSpeed*0.75 {
			break
		}
		stepHeld := frameXYDistance(frames[lastHeld].Origin, frames[next].Origin)
		if stepHeld > maxStallStep {
			break
		}
		if frameXYDistance(frames[start].Origin, frames[next].Origin) > maxStallDrift {
			break
		}
		if stepHeld > maxStepInHeld {
			maxStepInHeld = stepHeld
		}
		z := float64(frames[next].Origin[2])
		if z < minZ {
			minZ = z
		}
		if z > maxZ {
			maxZ = z
		}
		lastHeld = next
	}
	totalHeldDrift := frameXYDistance(frames[start].Origin, frames[lastHeld].Origin)

	if lastHeld-start < 2 || frameSourceGap(frames[start], frames[lastHeld]) < minHeldTicks {
		return frozenSpan{}, false
	}
	// Active per-tick vertical change (e.g. smooth stairs while horizontal is
	// held in a synthetic test) indicates intentional vertical movement, not a frozen snapshot.
	if maxZ-minZ > maxStallZDelta {
		return frozenSpan{}, false
	}

	// Scan forward from lastHeld+1 to find the end of the compensating burst.
	// HLTV delays often emit a stall, several offset/normal-speed frames, and
	// finally the catch-up burst 5-20 frames later; stopping before that burst
	// under-predicts velocity across the stalled segment.
	limit := minInt(len(frames)-1, start+maxSearchFrames)
	bestEnd := -1
	bestScore := math.MaxFloat64
	seenBurst := false

	for cand := lastHeld + 1; cand <= limit; cand++ {
		if frameSourceGap(frames[cand-1], frames[cand]) <= 0 {
			break
		}
		if frames[cand].PlayerButtons&(IN_JUMP|IN_USE) != 0 {
			break
		}
		stepDist := frameXYDistance(frames[cand-1].Origin, frames[cand].Origin)
		stepDt := frameSourceGap(frames[cand-1], frames[cand])
		stepSpeed := stepDist * tickRate / stepDt
		refSpeed := math.Max(frameHorizSpeed(frames[cand]), minSpeed)
		if stepSpeed > math.Max(refSpeed*1.35, 290.0) {
			seenBurst = true
		}

		// Extend through consecutive collinear burst steps before scoring.
		if cand+1 <= limit {
			nextDt := frameSourceGap(frames[cand], frames[cand+1])
			if nextDt > 0 && frames[cand+1].PlayerButtons&(IN_JUMP|IN_USE) == 0 {
				dx1 := float64(frames[cand].Origin[0] - frames[cand-1].Origin[0])
				dy1 := float64(frames[cand].Origin[1] - frames[cand-1].Origin[1])
				dx2 := float64(frames[cand+1].Origin[0] - frames[cand].Origin[0])
				dy2 := float64(frames[cand+1].Origin[1] - frames[cand].Origin[1])
				step2 := math.Hypot(dx2, dy2)
				vNext := step2 * tickRate / nextDt
				thresh := math.Max(refSpeed*1.35, 290.0)
				if stepSpeed > thresh && vNext > thresh && stepDist > 0 && step2 > 0 && (dx1*dx2+dy1*dy2) >= 0.9*stepDist*step2 {
					continue
				}
			}
		}

		// Require either a compensating catchup burst OR a genuinely frozen
		// stationary hold whose cumulative chord matches active motion velocity.
		totalDt := frameSourceGap(frames[start], frames[cand])
		if totalDt < minHeldTicks || totalDt > maxSpanTotalTicks {
			continue
		}
		dx := float64(frames[cand].Origin[0] - frames[start].Origin[0])
		dy := float64(frames[cand].Origin[1] - frames[start].Origin[1])
		dz := float64(frames[cand].Origin[2] - frames[start].Origin[2])
		distXY := math.Hypot(dx, dy)
		if distXY < 0.5 || math.Abs(dz) > maxVerticalSpan {
			continue
		}
		avgSpeed := distXY * tickRate / totalDt
		meanRec, sumVx, sumVy := spanMeanVelocity(frames, start, cand)
		if meanRec < 1.0 || avgSpeed > maxSpanSpeed {
			continue
		}
		if !seenBurst && (maxStepInHeld > 0.12 || totalHeldDrift > 0.25 || startSpeed < 60.0 || meanRec < 60.0 || avgSpeed < meanRec*0.75) {
			continue
		}
		// Never reconstruct a slow prefix (<0.65x recorded speed) unless it ends
		// right at a clean normal continuation; catch-up bursts will lift avgSpeed >= 0.65x.
		if avgSpeed < meanRec*0.65 || avgSpeed > math.Max(meanRec*1.85, maxSpanSpeed) {
			continue
		}
		sumV := math.Hypot(sumVx, sumVy)
		if sumV < 1.0 || (dx*sumVx+dy*sumVy) < minDirAgreement*distXY*sumV {
			continue
		}

		// Prefer the earliest endpoint where cumulative speed closely matches
		// recorded speed (or right after a burst completes).
		nextSteady := cand+1 > limit ||
			(frameSourceGap(frames[cand], frames[cand+1]) > 0 &&
				frameXYDistance(frames[cand].Origin, frames[cand+1].Origin)*tickRate/frameSourceGap(frames[cand], frames[cand+1]) <= math.Max(refSpeed*1.45, 310.0))
		if nextSteady {
			score := math.Abs(avgSpeed - meanRec)
			if seenBurst {
				bestEnd = cand
				break
			}
			if score < bestScore {
				bestScore = score
				bestEnd = cand
			}
		}
	}

	if bestEnd < 0 {
		return frozenSpan{}, false
	}
	return frozenSpan{start: start, lastHeld: lastHeld, end: bestEnd}, true
}

func spanMeanVelocity(frames []encoder.FrameInfo, start, end int) (meanSpeed, sumVx, sumVy float64) {
	count := end - start + 1
	if count <= 0 {
		return 0, 0, 0
	}
	var sumMag float64
	for k := start; k <= end; k++ {
		vx := float64(frames[k].ActualVelocity[0])
		vy := float64(frames[k].ActualVelocity[1])
		sumVx += vx
		sumVy += vy
		sumMag += math.Hypot(vx, vy)
	}
	return sumMag / float64(count), sumVx, sumVy
}

func applyFrozenSpan(frames []encoder.FrameInfo, span frozenSpan, tickRate float64, touched []bool) bool {
	totalDt := frameSourceGap(frames[span.start], frames[span.end])
	if totalDt <= 0 {
		return false
	}
	dx := float64(frames[span.end].Origin[0] - frames[span.start].Origin[0])
	dy := float64(frames[span.end].Origin[1] - frames[span.start].Origin[1])
	dz := float64(frames[span.end].Origin[2] - frames[span.start].Origin[2])
	interpZ := math.Abs(dz) > 0.25
	vx := float32(dx * tickRate / totalDt)
	vy := float32(dy * tickRate / totalDt)

	modified := false
	for k := span.start + 1; k < span.end; k++ {
		alpha := float32(frameSourceGap(frames[span.start], frames[k]) / totalDt)
		frames[k].Origin[0] = lerp(frames[span.start].Origin[0], frames[span.end].Origin[0], alpha)
		frames[k].Origin[1] = lerp(frames[span.start].Origin[1], frames[span.end].Origin[1], alpha)
		if interpZ {
			frames[k].Origin[2] = lerp(frames[span.start].Origin[2], frames[span.end].Origin[2], alpha)
		}
		frames[k].ActualVelocity[0] = vx
		frames[k].ActualVelocity[1] = vy
		if frames[k].AdditionalFields&encoder.FIELDS_ORIGIN != 0 {
			frames[k].AtOrigin = frames[k].Origin
		}
		if frames[k].AdditionalFields&encoder.FIELDS_VELOCITY != 0 {
			frames[k].AtVelocity[0] = vx
			frames[k].AtVelocity[1] = vy
		}
		touched[k] = true
		modified = true
	}
	return modified
}

// reconstructMoveInputs normalizes all recorded angles and solves inverse
// Source CUserCmd horizontal movement + WASD buttons from the trajectory.
func reconstructMoveInputs(frames []encoder.FrameInfo, tickRate float64) {
	for i := range frames {
		reconstructFrameMoveInput(frames, i, tickRate)
	}
}

func reconstructFrameMoveInput(frames []encoder.FrameInfo, idx int, tickRate float64) {
	f := &frames[idx]
	f.PredictedAngles[0] = normalizePitch(f.PredictedAngles[0])
	f.PredictedAngles[1] = normalizeYaw(f.PredictedAngles[1])

	yaw := float64(f.PredictedAngles[1])
	pitch := float64(f.PredictedAngles[0])
	v0x, v0y := float64(f.ActualVelocity[0]), float64(f.ActualVelocity[1])
	v0z := float64(f.ActualVelocity[2])
	speed0 := math.Hypot(v0x, v0y)
	crop := effectiveMoveCrop(f.PersistentButtons, f.MoveCropScale)

	var forward, right float32
	switch {
	case f.OnLadder && (math.Abs(v0z) > 15.0 || speed0 < 20.0):
		yawRad := yaw * Pi / 180.0
		pitchRad := pitch * Pi / 180.0
		lookX := math.Cos(yawRad) * math.Cos(pitchRad)
		lookY := math.Sin(yawRad) * math.Cos(pitchRad)
		lookZ := -math.Sin(pitchRad)
		if math.Abs(pitch) < 12.0 {
			if v0z >= 0 {
				forward = csLadderMoveSpeed
			} else {
				forward = -csLadderMoveSpeed
			}
		} else if lookX*v0x+lookY*v0y+lookZ*v0z >= 0 {
			forward = csLadderMoveSpeed
		} else {
			forward = -csLadderMoveSpeed
		}
	case idx+1 < len(frames) && tickRate > 0:
		dtTicks := frameSourceGap(frames[idx], frames[idx+1])
		if dtTicks > 0 && dtTicks <= 4.0 {
			forward, right = solveStepMoveInput(f, frames[idx+1], dtTicks, dtTicks/tickRate, yaw, crop)
		} else {
			forward, right = worldVelocityToMoveInputWithCrop(v0x, v0y, yaw, f.PersistentButtons, f.MoveCropScale)
		}
	default:
		forward, right = worldVelocityToMoveInputWithCrop(v0x, v0y, yaw, f.PersistentButtons, f.MoveCropScale)
	}

	f.PredictedVelocity[0] = forward
	f.PredictedVelocity[1] = right
	f.PredictedVelocity[2] = 0
	f.PlayerButtons = applyMovementButtons(f.PlayerButtons, forward, right)
}

func solveStepMoveInput(curr *encoder.FrameInfo, next encoder.FrameInfo, dtTicks, dtSec, yaw, crop float64) (float32, float32) {
	v0x, v0y := float64(curr.ActualVelocity[0]), float64(curr.ActualVelocity[1])
	v1x, v1y := float64(next.ActualVelocity[0]), float64(next.ActualVelocity[1])
	speed0 := math.Hypot(v0x, v0y)
	speed1 := math.Hypot(v1x, v1y)

	if curr.IsAirborne || curr.PlayerButtons&IN_JUMP != 0 {
		if speed0 < 1.0 && speed1 < 1.0 {
			return 0, 0
		}
		dvx, dvy := v1x-v0x, v1y-v0y
		dvMag := math.Hypot(dvx, dvy)
		if dvMag >= 2.0*dtTicks && dvMag < 120.0 {
			return worldVecToLocalMove(dvx, dvy, yaw, math.Min(csAirStrafeSpeed/crop, MaxMoveSpeed))
		}
		if speed1 >= 1.0 {
			return worldVelocityToMoveInputWithCrop(v1x, v1y, yaw, curr.PersistentButtons, curr.MoveCropScale)
		}
		return worldVelocityToMoveInputWithCrop(v0x, v0y, yaw, curr.PersistentButtons, curr.MoveCropScale)
	}

	vFricX, vFricY := applySourceFriction(v0x, v0y, speed0, dtSec)
	// Counter-strafe to rest if previous speed would still coast > 5 u/s under friction;
	// otherwise coast cleanly to zero without slamming against a wall.
	if speed1 < 1.0 {
		if speed0 >= 12.0 {
			fricSpeed := math.Hypot(vFricX, vFricY)
			if fricSpeed > 5.0*dtTicks {
				brakeWish := math.Min(fricSpeed/(csSvAccelerate*dtSec), csMaxGroundWish)
				return worldVecToLocalMove(-v0x, -v0y, yaw, math.Min(brakeWish/crop, MaxMoveSpeed))
			}
		}
		return 0, 0
	}
	if math.Hypot(v1x-v0x, v1y-v0y) > 80.0*dtTicks {
		return worldVelocityToMoveInputWithCrop(v1x, v1y, yaw, curr.PersistentButtons, curr.MoveCropScale)
	}

	dvx, dvy := v1x-vFricX, v1y-vFricY
	dvMag := math.Hypot(dvx, dvy)
	if dvMag < 0.35*dtTicks {
		// Pure friction coasting with movement keys released.
		return 0, 0
	}

	cosBetweenV := 1.0
	dvAlongV0 := dvMag
	if speed0 >= 1.0 {
		dvAlongV0 = (dvx*v0x + dvy*v0y) / speed0
		cosBetweenV = (v0x*v1x + v0y*v1y) / (speed0 * speed1)
	}
	// Do not invert movement keys into IN_BACK/opposite strafe from minor linear-interpolation
	// or slope quantization residuals (< 3.5 u/s per tick) while still moving forward.
	if dvAlongV0 < 0 && cosBetweenV > 0.7 && dvMag < 3.5*dtTicks {
		fricSpeed := math.Hypot(vFricX, vFricY)
		if speed1 >= fricSpeed-0.5*dtTicks && math.Abs(speed1-speed0) <= 2.5*dtTicks {
			return worldVelocityToMoveInputWithCrop(v1x, v1y, yaw, curr.PersistentButtons, curr.MoveCropScale)
		}
		return 0, 0
	}

	ux, uy := dvx/dvMag, dvy/dvMag
	proj1 := v1x*ux + v1y*uy
	accelWish := dvMag / (csSvAccelerate * dtSec)
	postCropWish := math.Max(proj1, accelWish)
	if cosBetweenV > 0.7 && dvAlongV0 > 0 {
		postCropWish = math.Max(postCropWish, speed1)
	}
	if postCropWish > csMaxGroundWish {
		postCropWish = csMaxGroundWish
	}
	inputSpeed := math.Min(postCropWish/crop, MaxMoveSpeed)
	return worldVecToLocalMove(ux, uy, yaw, inputSpeed)
}

func applySourceFriction(vx, vy, speed, dtSec float64) (float64, float64) {
	if speed < 0.1 {
		return 0, 0
	}
	control := math.Max(speed, csSvStopspeed)
	drop := control * csSvFriction * dtSec
	newSpeed := math.Max(0, speed-drop)
	scale := newSpeed / speed
	return vx * scale, vy * scale
}

func frameHorizSpeed(f encoder.FrameInfo) float64 {
	return math.Hypot(float64(f.ActualVelocity[0]), float64(f.ActualVelocity[1]))
}

func frameXYDistance(a, b [3]float32) float64 {
	return math.Hypot(float64(a[0])-float64(b[0]), float64(a[1])-float64(b[1]))
}

func frameSourceGap(a, b encoder.FrameInfo) float64 {
	return frameSourcePosition(b) - frameSourcePosition(a)
}

func frameSourcePosition(frame encoder.FrameInfo) float64 {
	if frame.SourcePosition != 0 {
		return frame.SourcePosition
	}
	return float64(frame.SourceTick)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// compactRedundantGOTVKeyframes trims optional 24-byte teleport payloads that
// are *exact copies* of their REC frame's own origin and velocity. Our BotMimic
// already evaluates the primary frame origin and corrects drift on EVERY tick,
// so processing a duplicate origin/velocity pair first adds only a lookup and
// another correction check. Do not alter native-rate recordings or semantic
// keyframes: retain recovery anchors at least twice per second plus all event,
// jump, teleport and nonidentical payload frames for safety and portability.
func compactRedundantGOTVKeyframes(frames []encoder.FrameInfo, sourceTickRate float64) int {
	if len(frames) < 3 || sourceTickRate <= 0 {
		return 0
	}
	const redundantFlags = encoder.FIELDS_ORIGIN | encoder.FIELDS_VELOCITY
	const criticalButtons = IN_ATTACK | IN_ATTACK2 | IN_JUMP | IN_USE | IN_RELOAD | IN_DROP
	const largeStep = 6.0
	keepInterval := sourceTickRate / 2.0
	lastAnchor := frameSourcePosition(frames[0])
	removed := 0
	for i := 1; i+1 < len(frames); i++ {
		frame := &frames[i]
		sourceTime := frameSourcePosition(*frame)
		if frame.AdditionalFields != redundantFlags ||
			frame.AtOrigin != frame.Origin ||
			frame.AtVelocity != frame.ActualVelocity {
			if frame.AdditionalFields != 0 {
				lastAnchor = sourceTime
			}
			continue
		}
		if frame.PlayerButtons&criticalButtons != 0 ||
			frame.PlayerImpulse != 0 ||
			frame.CSWeaponID != int32(CSWeapon_NONE) ||
			sourceTime <= lastAnchor ||
			sourceTime-lastAnchor >= keepInterval ||
			frame3DDistance(frame.Origin, frames[i-1].Origin) > largeStep ||
			frame3DDistance(frames[i+1].Origin, frame.Origin) > largeStep {
			lastAnchor = sourceTime
			continue
		}
		frame.AdditionalFields = 0
		frame.AtOrigin = [3]float32{}
		frame.AtVelocity = [3]float32{}
		removed++
	}
	return removed
}

func frame3DDistance(a, b [3]float32) float64 {
	dx := float64(a[0]) - float64(b[0])
	dy := float64(a[1]) - float64(b[1])
	dz := float64(a[2]) - float64(b[2])
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}
