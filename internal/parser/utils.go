package parser

import (
	"fmt"
	"math"

	encoder "github.com/hx-w/minidemo-encoder/internal/encoder"
	ilog "github.com/hx-w/minidemo-encoder/internal/logger"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

const Pi = 3.14159265358979323846
const (
	MaxMoveSpeed        = 450.0
	duckSpeedModifier   = 0.34
	csFlagDucking       = 1 << 1
	csMoveTypeLadder    = 9
	movementButtonMask  = IN_FORWARD | IN_BACK | IN_MOVELEFT | IN_MOVERIGHT
	moveButtonThreshold = 1.0
)

var bufWeaponMap map[string]int32 = make(map[string]int32)

type PlayerLastFrame struct {
	Position  [3]float32
	Velocity  [3]float32
	ViewAngle float64
	Tick      int
}

var playerLastFrame map[string]*PlayerLastFrame = make(map[string]*PlayerLastFrame)
var playerLastKeyframeTick map[string]int = make(map[string]int)

func checkError(err error) {
	if err != nil {
		ilog.ErrorLogger.Println(err.Error())
		panic(err)
	}
}

func normalizeSignedAngle(degree float32) float32 {
	if math.IsNaN(float64(degree)) || math.IsInf(float64(degree), 0) {
		return 0
	}
	v := math.Mod(float64(degree), 360.0)
	if v >= 180.0 {
		v -= 360.0
	} else if v < -180.0 {
		v += 360.0
	}
	return float32(v)
}

func normalizePitch(degree float32) float32 {
	v := normalizeSignedAngle(degree)
	if v > 89.0 {
		return 89.0
	}
	if v < -89.0 {
		return -89.0
	}
	return v
}

func normalizeYaw(degree float32) float32 {
	return normalizeSignedAngle(degree)
}

func parsePlayerInitFrame(player *common.Player, currentTick int) (parseErr error) {
	if player == nil {
		return nil
	}

	defer func() {
		if r := recover(); r != nil {
			ilog.WarningLogger.Printf("解析玩家初始帧失败 (%s): %v", player.Name, r)
			parseErr = fmt.Errorf("initialize player %q at tick %d: %v", player.Name, currentTick, r)
		}
	}()

	iFrameInit := encoder.FrameInitInfo{
		PlayerName: player.Name,
	}

	pos := player.Position()
	iFrameInit.Position[0] = float32(pos.X)
	iFrameInit.Position[1] = float32(pos.Y)
	iFrameInit.Position[2] = float32(pos.Z)

	initPitch := normalizePitch(player.ViewDirectionY())
	initYaw := normalizeYaw(player.ViewDirectionX())
	iFrameInit.Angles[0] = initPitch
	iFrameInit.Angles[1] = initYaw

	encoder.InitPlayer(iFrameInit)
	delete(bufWeaponMap, player.Name)
	delete(encoder.PlayerFramesMap, player.Name)
	delete(playerLastKeyframeTick, player.Name)

	vel := player.Velocity()
	playerLastFrame[player.Name] = &PlayerLastFrame{
		Position:  [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)},
		Velocity:  [3]float32{float32(vel.X), float32(vel.Y), float32(vel.Z)},
		ViewAngle: float64(initYaw),
		Tick:      currentTick,
	}

	teamName := "T"
	if player.Team == common.TeamCounterTerrorists {
		teamName = "CT"
	}
	ilog.InfoLogger.Printf("  初始化玩家: %s (%s) at (%.1f, %.1f, %.1f)",
		player.Name, teamName, pos.X, pos.Y, pos.Z)
	return nil
}

func normalizeDegree(degree float64) float64 {
	for degree >= 360.0 {
		degree -= 360.0
	}
	for degree < 0.0 {
		degree += 360.0
	}
	return degree
}

func radian2degree(radian float64) float64 {
	return normalizeDegree(radian * 180 / Pi)
}

// readPlayerMovementState extracts CS:GO movement flags/crop multiplier without
// guessing beyond what HandleDuckingSpeedCrop and entity movetype expose.
func readPlayerMovementState(player *common.Player) (moveCropScale float32, isAirborne, onLadder bool) {
	if player == nil {
		return 1.0, false, false
	}
	isAirborne = player.IsAirborne()
	if player.Entity == nil {
		if player.Flags().DuckingKeyPressed() || player.Flags().Ducking() {
			return duckSpeedModifier, isAirborne, false
		}
		return 1.0, isAirborne, false
	}
	if mt, ok := player.Entity.PropertyValue("movetype"); ok && mt.Int() == csMoveTypeLadder {
		onLadder = true
	}
	bDucking := false
	if bd, ok := player.Entity.PropertyValue("localdata.m_Local.m_bDucking"); ok {
		bDucking = bd.Int() != 0 || bd.BoolVal()
	}
	cropActive := player.Flags().DuckingKeyPressed() || bDucking || player.Flags().Ducking() || player.Flags().Get(csFlagDucking)
	if !cropActive {
		return 1.0, isAirborne, onLadder
	}
	pv, ok := player.Entity.PropertyValue("m_flDuckAmount")
	if !ok {
		return duckSpeedModifier, isAirborne, onLadder
	}
	da := float64(pv.Float())
	if da < 0 {
		da = 0
	} else if da > 1 {
		da = 1
	}
	return float32(1.0 - da*(1.0-duckSpeedModifier)), isAirborne, onLadder
}

func effectiveMoveCrop(persistentButtons int32, moveCropScale float32) float64 {
	if moveCropScale > 0 {
		crop := float64(moveCropScale)
		if crop < duckSpeedModifier {
			return duckSpeedModifier
		}
		if crop > 1.0 {
			return 1.0
		}
		return crop
	}
	if persistentButtons&IN_DUCK != 0 {
		return duckSpeedModifier
	}
	return 1.0
}

func worldVecToLocalMove(worldX, worldY, viewYawDegrees, inputSpeed float64) (moveForward, moveRight float32) {
	dirMag := math.Hypot(worldX, worldY)
	if dirMag < 1e-6 || inputSpeed <= 0 {
		return 0, 0
	}
	if inputSpeed > MaxMoveSpeed {
		inputSpeed = MaxMoveSpeed
	}
	angleRad := viewYawDegrees * Pi / 180.0
	sinAngle := math.Sin(angleRad)
	cosAngle := math.Cos(angleRad)

	relForward := (worldX*cosAngle + worldY*sinAngle) / dirMag
	relRight := (worldX*sinAngle - worldY*cosAngle) / dirMag

	return float32(relForward * inputSpeed), float32(relRight * inputSpeed)
}

func applyMovementButtons(buttons int32, moveForward, moveRight float32) int32 {
	buttons &^= movementButtonMask
	if moveForward > moveButtonThreshold {
		buttons |= IN_FORWARD
	} else if moveForward < -moveButtonThreshold {
		buttons |= IN_BACK
	}
	if moveRight > moveButtonThreshold {
		buttons |= IN_MOVERIGHT
	} else if moveRight < -moveButtonThreshold {
		buttons |= IN_MOVELEFT
	}
	return buttons
}

// worldVelocityToMoveInput converts a target horizontal velocity (in Source u/s)
// into local CUserCmd forwardmove/sidemove. CS:GO CheckParameters clamps inputs
// downward to m_flMaxSpeed (0.52*weapon for IN_SPEED) rather than scaling up,
// while HandleDuckingSpeedCrop multiplies forwardmove/sidemove by 0.34 when ducked.
func worldVelocityToMoveInputWithCrop(worldVelX, worldVelY, viewYawDegrees float64, persistentButtons int32, moveCropScale float32) (moveForward, moveRight float32) {
	velMag := math.Hypot(worldVelX, worldVelY)
	if velMag < 1.0 {
		return 0, 0
	}
	crop := effectiveMoveCrop(persistentButtons, moveCropScale)
	inputSpeed := math.Min(velMag/crop, MaxMoveSpeed)
	return worldVecToLocalMove(worldVelX, worldVelY, viewYawDegrees, inputSpeed)
}

func worldVelocityToMoveInput(worldVelX, worldVelY, viewYawDegrees float64, persistentButtons int32) (moveForward, moveRight float32) {
	return worldVelocityToMoveInputWithCrop(worldVelX, worldVelY, viewYawDegrees, persistentButtons, 0)
}

func shouldSetKeyframe(playerName string, currentTick, lastTick int, tickrate float64, fullsnap bool,
	currentPos, lastPos [3]float32, currentVel, lastVel [3]float32) bool {

	if fullsnap {
		return true
	}

	lastKeyframeTick, hasKeyframe := playerLastKeyframeTick[playerName]
	if !hasKeyframe || currentTick-lastKeyframeTick >= int(math.Round(tickrate)) {
		return true
	}

	tickGap := currentTick - lastTick
	if tickGap > 0 {
		dt := float64(tickGap) / tickrate
		predictX := lastPos[0] + lastVel[0]*float32(dt)
		predictY := lastPos[1] + lastVel[1]*float32(dt)

		errorX := currentPos[0] - predictX
		errorY := currentPos[1] - predictY
		posError := math.Sqrt(float64(errorX*errorX + errorY*errorY))

		if posError > 2.0 {
			return true
		}
	}

	velChangeX := currentVel[0] - lastVel[0]
	velChangeY := currentVel[1] - lastVel[1]
	velChange := math.Sqrt(float64(velChangeX*velChangeX + velChangeY*velChangeY))

	if velChange > 100.0 {
		return true
	}

	return false
}

func parsePlayerFrame(player *common.Player, addonButton int32, currentTick int, tickrate float64, fullsnap bool) (parseErr error) {
	if player == nil {
		return nil
	}

	defer func() {
		if r := recover(); r != nil {
			parseErr = fmt.Errorf("parse player %q tick %d: %v", player.Name, currentTick, r)
		}
	}()

	if !player.IsAlive() {
		return nil
	}

	iFrameInfo := new(encoder.FrameInfo)
	playerName := player.Name
	iFrameInfo.SourceTick = currentTick
	iFrameInfo.SourcePosition = float64(currentTick)

	vel := player.Velocity()
	pos := player.Position()
	viewAngleY := normalizePitch(player.ViewDirectionY()) // Pitch: ViewDirectionY in demoinfocs, normalized [-89, 89]
	viewAngleX := normalizeYaw(player.ViewDirectionX())   // Yaw: ViewDirectionX in demoinfocs, normalized [-180, 180)
	if !encoder.HasPlayerHeader(playerName) {
		// Late joins and recovery from missing RoundStart must still produce
		// a complete REC header before any frame is serialized.
		encoder.InitPlayer(encoder.FrameInitInfo{
			PlayerName: playerName,
			Position:   [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)},
			Angles:     [2]float32{viewAngleY, viewAngleX},
		})
	}

	lastFrame, hasLastFrame := playerLastFrame[playerName]
	currentPos := [3]float32{float32(pos.X), float32(pos.Y), float32(pos.Z)}
	currentVel := [3]float32{float32(vel.X), float32(vel.Y), float32(vel.Z)}

	iFrameInfo.ActualVelocity[0] = float32(vel.X)
	iFrameInfo.ActualVelocity[1] = float32(vel.Y)
	iFrameInfo.ActualVelocity[2] = float32(vel.Z)

	// Preserve the actual player input mode when converting measured world
	// velocity back into a Source usercmd movement axis.
	iFrameInfo.PersistentButtons = PersistentButtonConvert(player)
	moveCropScale, isAirborne, onLadder := readPlayerMovementState(player)
	iFrameInfo.MoveCropScale = moveCropScale
	iFrameInfo.IsAirborne = isAirborne
	iFrameInfo.OnLadder = onLadder
	// PredictedVelocity: 输入向量
	moveForward, moveRight := worldVelocityToMoveInputWithCrop(
		float64(vel.X),
		float64(vel.Y),
		float64(viewAngleX), // Input axes are relative to yaw, never pitch.
		iFrameInfo.PersistentButtons,
		moveCropScale,
	)

	iFrameInfo.PredictedVelocity[0] = moveForward
	iFrameInfo.PredictedVelocity[1] = moveRight
	// Source CUserCmd.upmove is input, NOT the vertical component of world
	// velocity. A jump/fall is driven by IN_JUMP and gravity; injecting an
	// observed vertical speed as upmove makes synthesized REC frames jerk.
	iFrameInfo.PredictedVelocity[2] = 0

	// 视角
	iFrameInfo.PredictedAngles[0] = viewAngleY
	iFrameInfo.PredictedAngles[1] = viewAngleX

	// 位置
	iFrameInfo.Origin[0] = float32(pos.X)
	iFrameInfo.Origin[1] = float32(pos.Y)
	iFrameInfo.Origin[2] = float32(pos.Z)

	iFrameInfo.PlayerImpulse = 0
	iFrameInfo.PlayerSeed = 0
	iFrameInfo.PlayerSubtype = 0
	iFrameInfo.PlayerButtons = applyMovementButtons(iFrameInfo.PersistentButtons|addonButton, moveForward, moveRight)

	// 武器编码
	var currWeaponID int32 = 0
	activeWeapon := player.ActiveWeapon()
	if activeWeapon != nil {
		currWeaponID = int32(WeaponStr2ID(activeWeapon.String()))
	}

	if len(encoder.PlayerFramesMap[playerName]) == 0 {
		iFrameInfo.CSWeaponID = currWeaponID
		bufWeaponMap[playerName] = currWeaponID
	} else if currWeaponID == bufWeaponMap[playerName] {
		iFrameInfo.CSWeaponID = int32(CSWeapon_NONE)
	} else {
		iFrameInfo.CSWeaponID = currWeaponID
		bufWeaponMap[playerName] = currWeaponID
	}

	var lastPos [3]float32
	var lastVel [3]float32
	lastTick := currentTick
	if hasLastFrame {
		lastPos = lastFrame.Position
		lastVel = lastFrame.Velocity
		lastTick = lastFrame.Tick
	}

	if shouldSetKeyframe(playerName, currentTick, lastTick, tickrate, fullsnap, currentPos, lastPos, currentVel, lastVel) {
		iFrameInfo.AdditionalFields |= encoder.FIELDS_ORIGIN
		iFrameInfo.AtOrigin[0] = float32(pos.X)
		iFrameInfo.AtOrigin[1] = float32(pos.Y)
		iFrameInfo.AtOrigin[2] = float32(pos.Z)

		iFrameInfo.AdditionalFields |= encoder.FIELDS_VELOCITY
		iFrameInfo.AtVelocity[0] = float32(vel.X)
		iFrameInfo.AtVelocity[1] = float32(vel.Y)
		iFrameInfo.AtVelocity[2] = iFrameInfo.ActualVelocity[2]
		playerLastKeyframeTick[playerName] = currentTick
	}

	playerLastFrame[playerName] = &PlayerLastFrame{
		Position:  currentPos,
		Velocity:  currentVel,
		ViewAngle: float64(viewAngleX),
		Tick:      currentTick,
	}

	encoder.PlayerFramesMap[playerName] = append(encoder.PlayerFramesMap[playerName], *iFrameInfo)
	return nil
}

func saveToRecFile(player *common.Player, roundNum int32) error {
	if player == nil {
		return nil
	}

	// bot_replay.sp builds round paths with uppercase "T" / "CT".
	// Windows hides casing errors, but Linux SourceMod servers do not.
	teamSuffix := "T"
	if player.Team == common.TeamCounterTerrorists {
		teamSuffix = "CT"
	}

	return encoder.WriteToRecFile(player.Name, roundNum, teamSuffix)
}

func lerp(a, b, t float32) float32 {
	return a + (b-a)*t
}

func catmullRom(p0, p1, p2, p3, t float32) float32 {
	t2 := t * t
	t3 := t2 * t

	return 0.5 * ((2.0 * p1) +
		(-p0+p2)*t +
		(2.0*p0-5.0*p1+4.0*p2-p3)*t2 +
		(-p0+3.0*p1-3.0*p2+p3)*t3)
}

func lerpAngle(a, b, t float32) float32 {
	aNorm := normalizeSignedAngle(a)
	bNorm := normalizeSignedAngle(b)
	diff := bNorm - aNorm
	if diff > 180 {
		diff -= 360
	} else if diff < -180 {
		diff += 360
	}
	return normalizeSignedAngle(aNorm + diff*t)
}
