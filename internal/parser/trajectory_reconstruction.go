package parser

import (
	"math"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

// stabilizeGOTVTrajectory reconciles the position and the implied horizontal
// usercmd for ordinary grounded GOTV motion. Source 1 broadcasts can hold
// networked origins for several demo frames despite reporting nonzero velocity,
// then jump to the next received origin. Independent interpolation of the
// position and velocity preserves those short stalls and causes BotMimic to
// repeatedly reset the pawn to its keyframe.
//
// Keep this deliberately conservative: true teleports, sharp turns, jumps,
// use interactions, and vertical motion are not synthesized. Recorded Z,
// angles, buttons, weapons, and frame times are never changed. Corrections are
// bounded to 3 Source units; the input/velocity is re-derived ONLY around a
// modified position, and explicit positional keyframes follow that change.
func stabilizeGOTVTrajectory(frames []encoder.FrameInfo, tickRate float64) (int, int) {
	const (
		radius                  = 3
		maxAdjustment           = 3.0
		minSpeed                = 50.0
		maxTickStep             = 9.0
		maxZVariation           = 1.2
		minDirectionalAgreement = 0.4
		maxDerivedSpeed         = 340.0
	)
	if len(frames) <= radius*2+2 || tickRate <= 0 {
		return 0, 0
	}
	weights := [radius*2 + 1]float64{1, 2, 3, 4, 3, 2, 1}
	positions := make([][3]float32, len(frames))
	for i := range frames {
		positions[i] = frames[i].Origin
	}
	touched := make([]bool, len(frames))
	adjusted := 0
	for i := radius; i < len(frames)-radius; i++ {
		first := i - radius
		last := i + radius
		minZ, maxZ := float64(positions[first][2]), float64(positions[first][2])
		var vx, vy, speed float64
		anomaly := false
		discontinuity := false
		for k := first; k <= last; k++ {
			p := positions[k]
			z := float64(p[2])
			if z < minZ {
				minZ = z
			}
			if z > maxZ {
				maxZ = z
			}
			if frames[k].PlayerButtons&(IN_JUMP|IN_USE) != 0 {
				discontinuity = true
			}
			vx += float64(frames[k].ActualVelocity[0])
			vy += float64(frames[k].ActualVelocity[1])
			speed += math.Hypot(float64(frames[k].ActualVelocity[0]), float64(frames[k].ActualVelocity[1]))
			if k == first {
				continue
			}
			dx := float64(p[0] - positions[k-1][0])
			dy := float64(p[1] - positions[k-1][1])
			step := math.Hypot(dx, dy)
			if step > maxTickStep {
				discontinuity = true
			}
			sourceGap := frameSourcePosition(frames[k]) - frameSourcePosition(frames[k-1])
			if sourceGap <= 0 {
				discontinuity = true
				continue
			}
			localSpeed := math.Hypot(float64(frames[k].ActualVelocity[0]), float64(frames[k].ActualVelocity[1]))
			if localSpeed > minSpeed &&
				(step < 0.02 || math.Abs(step*tickRate/sourceGap-localSpeed) > 85) {
				anomaly = true
			}
		}
		if discontinuity || !anomaly || maxZ-minZ > maxZVariation || speed/float64(len(weights)) < minSpeed {
			continue
		}
		dx := float64(positions[last][0] - positions[first][0])
		dy := float64(positions[last][1] - positions[first][1])
		distance := math.Hypot(dx, dy)
		windowTicks := frameSourcePosition(frames[last]) - frameSourcePosition(frames[first])
		if windowTicks <= 0 || distance < 0.5 ||
			distance/windowTicks*tickRate > maxDerivedSpeed {
			continue
		}
		if dx*vx+dy*vy < minDirectionalAgreement*distance*math.Hypot(vx, vy) {
			continue
		}
		// Do not round sharp corners through walls or other obstacles.
		lx := float64(positions[i][0] - positions[first][0])
		ly := float64(positions[i][1] - positions[first][1])
		rx := float64(positions[last][0] - positions[i][0])
		ry := float64(positions[last][1] - positions[i][1])
		lm, rm := math.Hypot(lx, ly), math.Hypot(rx, ry)
		if lm > 0.4 && rm > 0.4 &&
			lx*rx+ly*ry < minDirectionalAgreement*lm*rm {
			continue
		}
		var targetX, targetY float64
		for k, w := range weights {
			targetX += w * float64(positions[first+k][0])
			targetY += w * float64(positions[first+k][1])
		}
		targetX /= 16
		targetY /= 16
		correctionX := targetX - float64(positions[i][0])
		correctionY := targetY - float64(positions[i][1])
		magnitude := math.Hypot(correctionX, correctionY)
		if magnitude < 0.015 {
			continue
		}
		if magnitude > maxAdjustment {
			scale := maxAdjustment / magnitude
			correctionX *= scale
			correctionY *= scale
		}
		frames[i].Origin[0] = float32(float64(positions[i][0]) + correctionX)
		frames[i].Origin[1] = float32(float64(positions[i][1]) + correctionY)
		// These are the same serialized keyframe positions that BotMimic
		// applies when it detects divergence; leaving the old one would undo
		// the stabilized path.
		if frames[i].AdditionalFields&encoder.FIELDS_ORIGIN != 0 {
			frames[i].AtOrigin[0] = frames[i].Origin[0]
			frames[i].AtOrigin[1] = frames[i].Origin[1]
		}
		touched[i] = true
		adjusted++
	}
	if adjusted == 0 {
		return 0, 0
	}
	inputs := 0
	for i := 1; i+1 < len(frames); i++ {
		if !touched[i-1] && !touched[i] && !touched[i+1] {
			continue
		}
		dtTicks := frameSourcePosition(frames[i+1]) - frameSourcePosition(frames[i-1])
		if dtTicks <= 0 {
			continue
		}
		factor := tickRate / dtTicks
		velocityX := float64(frames[i+1].Origin[0]-frames[i-1].Origin[0]) * factor
		velocityY := float64(frames[i+1].Origin[1]-frames[i-1].Origin[1]) * factor
		speed := math.Hypot(velocityX, velocityY)
		oldX := float64(frames[i].ActualVelocity[0])
		oldY := float64(frames[i].ActualVelocity[1])
		if speed < 0.5 || speed > maxDerivedSpeed ||
			velocityX*oldX+velocityY*oldY < 0.3*speed*math.Hypot(oldX, oldY) {
			continue
		}
		frames[i].ActualVelocity[0] = float32(velocityX)
		frames[i].ActualVelocity[1] = float32(velocityY)
		yaw := float64(frames[i].PredictedAngles[1])
		forward, side := worldVelocityToMoveInput(velocityX, velocityY, yaw, frames[i].PersistentButtons)
		frames[i].PredictedVelocity[0] = forward
		frames[i].PredictedVelocity[1] = side
		if frames[i].AdditionalFields&encoder.FIELDS_VELOCITY != 0 {
			frames[i].AtVelocity[0] = float32(velocityX)
			frames[i].AtVelocity[1] = float32(velocityY)
		}
		inputs++
	}
	return adjusted, inputs
}

func frameSourcePosition(frame encoder.FrameInfo) float64 {
	if frame.SourcePosition != 0 {
		return frame.SourcePosition
	}
	return float64(frame.SourceTick)
}
