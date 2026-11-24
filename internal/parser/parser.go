package parser

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
	ilog "github.com/hx-w/minidemo-encoder/internal/logger"
	dem "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
	events "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/events"
)

func getTeamPlayers(gs dem.GameState) (tPlayers, ctPlayers []*common.Player) {
	if tTeam := gs.TeamTerrorists(); tTeam != nil {
		tPlayers = tTeam.Members()
	}
	if ctTeam := gs.TeamCounterTerrorists(); ctTeam != nil {
		ctPlayers = ctTeam.Members()
	}
	return tPlayers, ctPlayers
}

func getAllPlayers(gs dem.GameState) []*common.Player {
	tPlayers, ctPlayers := getTeamPlayers(gs)
	return append(tPlayers, ctPlayers...)
}

func getTotalScore(gs dem.GameState) int {
	total := 0
	if team := gs.TeamTerrorists(); team != nil {
		total += team.Score()
	}
	if team := gs.TeamCounterTerrorists(); team != nil {
		total += team.Score()
	}
	return total
}

type TickPlayer struct {
	tick    int
	steamid uint64
}

type RoundInfo struct {
	roundNum        int
	freezetimeStart int
	freezetimeEnd   int
	roundEnd        int
	inFreezeTime    bool
	isHalftime      bool
	started         bool
	buyTimeEnd      int
	dropAllowedTick int
	recordStartTick int
}

type C4HolderInfo struct {
	RoundNum   int    `json:"round"`
	PlayerName string `json:"player_name"`
	SteamID    uint64 `json:"steamid,omitempty"`
}

type C4StateInfo struct {
	RoundNum   int    `json:"round"`
	State      string `json:"state"`
	PlayerName string `json:"player_name,omitempty"`
	SteamID    uint64 `json:"steamid,omitempty"`
	Position   string `json:"position,omitempty"`
	CapturedAt string `json:"captured_at"`
}

type BombPlantInfo struct {
	Round                   int     `json:"round"`
	PlayerName              string  `json:"player_name"`
	Site                    string  `json:"site"`
	BeginTick               int     `json:"begin_tick"`
	PlantTick               int     `json:"plant_tick"`
	BeginTimeFromRoundStart float64 `json:"begin_time_from_round_start"`
	PlantTimeFromRoundStart float64 `json:"plant_time_from_round_start"`
	BeginTimeAfterFreeze    float64 `json:"begin_time_after_freeze"`
	PlantTimeAfterFreeze    float64 `json:"plant_time_after_freeze"`
}

type ChatMessage struct {
	Round      int     `json:"round"`
	Time       float64 `json:"time"`
	PlayerName string  `json:"player_name"`
	Team       string  `json:"team"`
	Message    string  `json:"message"`
	IsTeamChat bool    `json:"is_team_chat"`
}

type PlayerInfo struct {
	SteamID       uint64 `json:"steamid"`
	CrosshairCode string `json:"crosshair_code"`
}

type SpawnPosition struct {
	PlayerName string `json:"player_name"`
	Team       string `json:"team"`
	Position   string `json:"position"`
}

type RoundSpawnData struct {
	Round  int             `json:"round"`
	Spawns []SpawnPosition `json:"spawns"`
}

var (
	allRoundsFreezeInfo   []string
	allFreezeDurations    []float64
	allPurchaseData       AllRoundsPurchaseData
	weaponTracker         *WeaponTracker
	currentRoundPurchases *RoundPurchaseData
	outputBaseDir         string

	detectedTickRate  float64 = 128.0
	detectedFrameRate float64 = 128.0
	timeScaleFactor   float64 = 1.0
	frameRateDetected bool    = false
	needInterpolation bool    = false
	targetFrameRate   float64 = 128.0

	allC4Holders     []C4HolderInfo
	allC4States      []C4StateInfo
	allBombPlants    []BombPlantInfo
	pendingBombPlant *BombPlantInfo
	allChatMessages  []ChatMessage
	allRoundsSpawns  []RoundSpawnData
	allPlayersInfo   map[string]*PlayerInfo

	buttonTickMap map[TickPlayer]int32
	// A grenade weapon_fire event marks release, not an attack press.
	// Reconstruct bounded input after frame interpolation.
	grenadeFireEvidenceByPlayer map[string][]grenadeFireEvidence

	playerScopeStates map[string]sniperScopeState

	recentPickups map[TickPlayer]int

	recordMode      string  = "late_start" // late_start full
	lateStartOffset float64 = 1.0
)

func initializePlayerInRound(player *common.Player, roundPurchases *RoundPurchaseData) {
	if player == nil || roundPurchases == nil {
		return
	}

	playerName := player.Name
	delete(roundPurchases.T, playerName)
	delete(roundPurchases.CT, playerName)

	var teamMap map[string]*PlayerPurchaseData
	if player.Team == common.TeamTerrorists {
		teamMap = roundPurchases.T
	} else if player.Team == common.TeamCounterTerrorists {
		teamMap = roundPurchases.CT
	}

	if teamMap != nil {
		teamMap[playerName] = &PlayerPurchaseData{
			InitialInventory:      getFinalInventory(player),
			Purchases:             []PurchaseRecord{},
			FreezetimeEndGrenades: []string{},
		}
	}
}

// 根据相邻 Demo 帧的真实 tick 间隔补齐回放帧。
func interpolateFrames(playerName string, steamID uint64, targetRate, tickrate float64) {
	frames := encoder.PlayerFramesMap[playerName]
	if len(frames) == 0 {
		return
	}
	if len(frames) < 2 {
		if eventButtons, ok := buttonTickMap[TickPlayer{frames[0].SourceTick, steamID}]; ok {
			frames[0].PlayerButtons |= eventButtons
		}
		reconstructMoveInputs(frames, tickrate)
		encoder.PlayerFramesMap[playerName] = frames
		return
	}

	applyExactButtons := func(frame encoder.FrameInfo) encoder.FrameInfo {
		if eventButtons, ok := buttonTickMap[TickPlayer{frame.SourceTick, steamID}]; ok {
			frame.PlayerButtons |= eventButtons
		}
		return frame
	}

	interpolated := make([]encoder.FrameInfo, 0, len(frames))
	interpolated = append(interpolated, applyExactButtons(frames[0]))

	for i := 0; i < len(frames)-1; i++ {
		prevFrame := frames[i]
		nextFrame := frames[i+1]
		tickGap := nextFrame.SourceTick - prevFrame.SourceTick
		if tickGap <= 0 {
			if tickGap == 0 && len(interpolated) > 0 {
				// Coalesce duplicate same-tick snapshots without adding an extra playback frame.
				last := &interpolated[len(interpolated)-1]
				mergedNext := applyExactButtons(nextFrame)
				last.PlayerButtons = (last.PlayerButtons &^ movementButtonMask) | (mergedNext.PlayerButtons &^ movementButtonMask)
				last.PersistentButtons = mergedNext.PersistentButtons
				if last.CSWeaponID == int32(CSWeapon_NONE) && mergedNext.CSWeaponID != int32(CSWeapon_NONE) {
					last.CSWeaponID = mergedNext.CSWeaponID
				}
				if mergedNext.AdditionalFields != 0 {
					last.AdditionalFields |= mergedNext.AdditionalFields
					last.AtOrigin = mergedNext.AtOrigin
					last.AtAngles = mergedNext.AtAngles
					last.AtVelocity = mergedNext.AtVelocity
				}
				last.Origin = mergedNext.Origin
				last.ActualVelocity = mergedNext.ActualVelocity
				last.PredictedAngles = mergedNext.PredictedAngles
			}
			continue
		}

		steps := int(math.Round(float64(tickGap) * targetRate / tickrate))
		if steps < 1 {
			steps = 1
		}

		persistentButtons := prevFrame.PersistentButtons
		interpAirborne := nextFrame.IsAirborne &&
			(prevFrame.IsAirborne || prevFrame.PlayerButtons&IN_JUMP != 0 || nextFrame.Origin[2] > prevFrame.Origin[2]+0.5)
		interpLadder := prevFrame.OnLadder && nextFrame.OnLadder
		for step := 1; step < steps; step++ {
			t := float32(step) / float32(steps)
			actualVelocity := [3]float32{
				lerp(prevFrame.ActualVelocity[0], nextFrame.ActualVelocity[0], t),
				lerp(prevFrame.ActualVelocity[1], nextFrame.ActualVelocity[1], t),
				lerp(prevFrame.ActualVelocity[2], nextFrame.ActualVelocity[2], t),
			}
			predictedVelocity := [3]float32{
				lerp(prevFrame.PredictedVelocity[0], nextFrame.PredictedVelocity[0], t),
				lerp(prevFrame.PredictedVelocity[1], nextFrame.PredictedVelocity[1], t),
				lerp(prevFrame.PredictedVelocity[2], nextFrame.PredictedVelocity[2], t),
			}
			pitch := normalizePitch(lerpAngle(prevFrame.PredictedAngles[0], nextFrame.PredictedAngles[0], t))
			yaw := normalizeYaw(lerpAngle(prevFrame.PredictedAngles[1], nextFrame.PredictedAngles[1], t))
			origin := [3]float32{
				lerp(prevFrame.Origin[0], nextFrame.Origin[0], t),
				lerp(prevFrame.Origin[1], nextFrame.Origin[1], t),
				lerp(prevFrame.Origin[2], nextFrame.Origin[2], t),
			}
			moveCropScale := prevFrame.MoveCropScale
			if prevFrame.MoveCropScale > 0 && nextFrame.MoveCropScale > 0 {
				moveCropScale = lerp(prevFrame.MoveCropScale, nextFrame.MoveCropScale, t)
			}
			sourcePosition := float64(prevFrame.SourceTick) + float64(tickGap)*float64(t)
			sourceTick := int(math.Round(sourcePosition))
			var eventButtons int32
			if math.Abs(sourcePosition-float64(sourceTick)) < 0.000001 {
				if exactButtons, ok := buttonTickMap[TickPlayer{sourceTick, steamID}]; ok {
					eventButtons = exactButtons
				}
			}
			if persistentButtons&IN_USE == 0 && nextFrame.PersistentButtons&IN_USE != 0 && eventButtons&IN_USE != 0 {
				persistentButtons |= IN_USE
			}
			buttons := persistentButtons | eventButtons
			interpFrame := encoder.FrameInfo{
				SourceTick:        sourceTick,
				SourcePosition:    sourcePosition,
				PersistentButtons: persistentButtons,
				MoveCropScale:     moveCropScale,
				IsAirborne:        interpAirborne,
				OnLadder:          interpLadder,
				ActualVelocity:    actualVelocity,
				PredictedVelocity: predictedVelocity,
				PredictedAngles: [2]float32{
					pitch,
					yaw,
				},
				Origin:           origin,
				PlayerButtons:    buttons,
				PlayerSubtype:    prevFrame.PlayerSubtype,
				CSWeaponID:       int32(CSWeapon_NONE),
				AdditionalFields: 0,
			}
			interpolated = append(interpolated, interpFrame)
		}

		interpolated = append(interpolated, applyExactButtons(nextFrame))
	}

	// Reconstruct stalled HLTV/GOTV snapshots across BOTH native-rate and
	// upsampled demos (the span filter is a no-op on clean continuous paths),
	// then solve consistent Source movement inputs and WASD buttons.
	adjustedPositions, adjustedInputs := stabilizeGOTVTrajectory(interpolated, tickrate)
	reconstructMoveInputs(interpolated, tickrate)
	removedSnapshots := 0
	if needInterpolation {
		removedSnapshots = compactRedundantGOTVKeyframes(interpolated, tickrate)
	}
	if adjustedPositions > 0 || removedSnapshots > 0 {
		ilog.InfoLogger.Printf("GOTV REC replay motion optimized %s: positions=%d inputs=%d duplicate_keyframes_removed=%d",
			playerName, adjustedPositions, adjustedInputs, removedSnapshots)
	}
	encoder.PlayerFramesMap[playerName] = interpolated
}

func lastActiveWeaponBefore(frames []encoder.FrameInfo, beforeIdx int) int32 {
	for i := beforeIdx - 1; i >= 0; i-- {
		if frames[i].CSWeaponID != int32(CSWeapon_NONE) {
			return frames[i].CSWeaponID
		}
	}
	return int32(CSWeapon_NONE)
}

func trimFramesFromTick(playerName string, steamID uint64, startTick int, tickrate float64) bool {
	frames := encoder.PlayerFramesMap[playerName]
	if len(frames) == 0 {
		return false
	}

	first := sort.Search(len(frames), func(i int) bool {
		return frames[i].SourceTick >= startTick
	})
	if first >= len(frames) {
		return false
	}
	if first == 0 || frames[first].SourceTick == startTick {
		trimmed := append([]encoder.FrameInfo(nil), frames[first:]...)
		if first > 0 && trimmed[0].CSWeaponID == int32(CSWeapon_NONE) {
			trimmed[0].CSWeaponID = lastActiveWeaponBefore(frames, first)
		}
		trimmed[0].PredictedAngles[0] = normalizePitch(trimmed[0].PredictedAngles[0])
		trimmed[0].PredictedAngles[1] = normalizeYaw(trimmed[0].PredictedAngles[1])
		if exactButtons, ok := buttonTickMap[TickPlayer{trimmed[0].SourceTick, steamID}]; ok {
			trimmed[0].PlayerButtons |= exactButtons
		}
		encoder.PlayerFramesMap[playerName] = trimmed
		return true
	}

	prevFrame := frames[first-1]
	nextFrame := frames[first]
	tickGap := nextFrame.SourceTick - prevFrame.SourceTick
	if tickGap <= 0 {
		trimmed := append([]encoder.FrameInfo(nil), frames[first:]...)
		if trimmed[0].CSWeaponID == int32(CSWeapon_NONE) {
			trimmed[0].CSWeaponID = lastActiveWeaponBefore(frames, first)
		}
		trimmed[0].PredictedAngles[0] = normalizePitch(trimmed[0].PredictedAngles[0])
		trimmed[0].PredictedAngles[1] = normalizeYaw(trimmed[0].PredictedAngles[1])
		encoder.PlayerFramesMap[playerName] = trimmed
		return true
	}

	t := float32(startTick-prevFrame.SourceTick) / float32(tickGap)
	origin := [3]float32{
		lerp(prevFrame.Origin[0], nextFrame.Origin[0], t),
		lerp(prevFrame.Origin[1], nextFrame.Origin[1], t),
		lerp(prevFrame.Origin[2], nextFrame.Origin[2], t),
	}
	actualVelocity := [3]float32{
		lerp(prevFrame.ActualVelocity[0], nextFrame.ActualVelocity[0], t),
		lerp(prevFrame.ActualVelocity[1], nextFrame.ActualVelocity[1], t),
		lerp(prevFrame.ActualVelocity[2], nextFrame.ActualVelocity[2], t),
	}
	predictedVelocity := [3]float32{
		lerp(prevFrame.PredictedVelocity[0], nextFrame.PredictedVelocity[0], t),
		lerp(prevFrame.PredictedVelocity[1], nextFrame.PredictedVelocity[1], t),
		lerp(prevFrame.PredictedVelocity[2], nextFrame.PredictedVelocity[2], t),
	}
	pitch := normalizePitch(lerpAngle(prevFrame.PredictedAngles[0], nextFrame.PredictedAngles[0], t))
	yaw := normalizeYaw(lerpAngle(prevFrame.PredictedAngles[1], nextFrame.PredictedAngles[1], t))
	moveCropScale := prevFrame.MoveCropScale
	if prevFrame.MoveCropScale > 0 && nextFrame.MoveCropScale > 0 {
		moveCropScale = lerp(prevFrame.MoveCropScale, nextFrame.MoveCropScale, t)
	}
	persistentButtons := prevFrame.PersistentButtons
	var eventButtons int32
	if exactButtons, ok := buttonTickMap[TickPlayer{startTick, steamID}]; ok {
		eventButtons = exactButtons
	}
	if persistentButtons&IN_USE == 0 && nextFrame.PersistentButtons&IN_USE != 0 && eventButtons&IN_USE != 0 {
		persistentButtons |= IN_USE
	}
	buttons := applyMovementButtons(persistentButtons|eventButtons, predictedVelocity[0], predictedVelocity[1])

	activeWeapon := lastActiveWeaponBefore(frames, first)

	boundary := encoder.FrameInfo{
		SourceTick:        startTick,
		SourcePosition:    float64(startTick),
		PersistentButtons: persistentButtons,
		MoveCropScale:     moveCropScale,
		IsAirborne:        prevFrame.IsAirborne,
		OnLadder:          prevFrame.OnLadder,
		ActualVelocity:    actualVelocity,
		PredictedVelocity: predictedVelocity,
		PredictedAngles: [2]float32{
			pitch,
			yaw,
		},
		Origin:           origin,
		PlayerButtons:    buttons,
		PlayerSubtype:    prevFrame.PlayerSubtype,
		CSWeaponID:       activeWeapon,
		AdditionalFields: 0,
	}

	trimmed := make([]encoder.FrameInfo, 0, len(frames)-first+1)
	trimmed = append(trimmed, boundary)
	trimmed = append(trimmed, frames[first:]...)
	encoder.PlayerFramesMap[playerName] = trimmed
	return true
}

// 帧率检测
func detectActualFrameRate(parser dem.Parser) {
	var (
		frameSamples  []float64
		lastFrameTick int
		sampleCount   int
		maxSamples    = 500
	)

	parser.RegisterEventHandler(func(e events.FrameDone) {
		gs := parser.GameState()

		if gs.IsWarmupPeriod() || frameRateDetected {
			return
		}

		currentTick := gs.IngameTick()

		if lastFrameTick > 0 {
			tickDiff := currentTick - lastFrameTick
			if tickDiff > 0 && tickDiff < 10 {
				frameSamples = append(frameSamples, float64(tickDiff))
				sampleCount++
			}
		}

		lastFrameTick = currentTick

		if sampleCount >= maxSamples {
			frameRateDetected = true

			var sum float64
			for _, sample := range frameSamples {
				sum += sample
			}
			avgTicksPerFrame := sum / float64(len(frameSamples))

			detectedTickRate = parser.TickRate()
			detectedFrameRate = detectedTickRate / avgTicksPerFrame
			timeScaleFactor = detectedFrameRate / detectedTickRate

			needInterpolation = detectedFrameRate < targetFrameRate
			if needInterpolation {
				ilog.InfoLogger.Printf("将从 %.2f fps 插帧到 %.2f fps", detectedFrameRate, targetFrameRate)
			}

			ilog.InfoLogger.Printf("========== 帧率检测结果 ==========")
			ilog.InfoLogger.Printf("Demo Tick Rate: %.2f", detectedTickRate)
			ilog.InfoLogger.Printf("实际帧率: %.2f fps", detectedFrameRate)
			ilog.InfoLogger.Printf("平均每帧间隔: %.2f ticks", avgTicksPerFrame)
			ilog.InfoLogger.Printf("==================================")

			saveDemoInfo()
		}
	})
}

func getAdjustedTime(tickDiff int, tickRate float64) float64 {
	return float64(tickDiff) / tickRate
}

func getBombsiteName(site events.Bombsite) string {
	switch site {
	case events.BombsiteA:
		return "A"
	case events.BombsiteB:
		return "B"
	default:
		return "Unknown"
	}
}

func getRoundTimes(round *RoundInfo, tick int, tickRate float64) (float64, float64) {
	if round == nil {
		return 0, 0
	}
	return getAdjustedTime(tick-round.freezetimeStart, tickRate),
		getAdjustedTime(tick-round.freezetimeEnd, tickRate)
}

func saveDemoInfo() {
	infoFile := filepath.Join(outputBaseDir, "demo_info.json")

	info := map[string]interface{}{
		"tick_rate":   detectedTickRate,
		"frame_rate":  detectedFrameRate,
		"output_rate": targetFrameRate,
		"time_scale":  timeScaleFactor,
	}

	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		ilog.ErrorLogger.Printf("保存demo信息失败: %s\n", err.Error())
		return
	}

	os.WriteFile(infoFile, data, 0644)
	ilog.InfoLogger.Printf("Demo信息已保存到: %s", infoFile)
}

type sniperScopeState struct {
	weaponID         int64
	zoomLevel        int
	shotUnscopedTick int
}

// 判断是否为狙击步枪
func isSniperRifle(weapon *common.Equipment) bool {
	if weapon == nil {
		return false
	}
	switch weapon.Type {
	case common.EqAWP, common.EqScout, common.EqG3SG1, common.EqScar20, common.EqSG556, common.EqAUG:
		return true
	}
	return false
}

func isBoltActionSniper(weapon *common.Equipment) bool {
	if weapon == nil {
		return false
	}
	return weapon.Type == common.EqAWP || weapon.Type == common.EqScout
}

func updateSniperScopeButton(player *common.Player, activeWeapon *common.Equipment, currentTick int, tickRate float64, currentButtons int32) int32 {
	if player == nil {
		return 0
	}
	if !isSniperRifle(activeWeapon) {
		return stepSniperScopeState(player.Name, 0, false, false, 0, false, currentTick, tickRate, currentButtons)
	}

	currentZoom := int(activeWeapon.ZoomLevel())
	if currentZoom == 0 && player.IsScoped() {
		currentZoom = 1
	}

	currentResumeZoom := false
	if player.Entity != nil {
		if pv, ok := player.Entity.PropertyValue("m_bResumeZoom"); ok {
			currentResumeZoom = pv.BoolVal()
		}
	}

	return stepSniperScopeState(
		player.Name,
		activeWeapon.UniqueID(),
		true,
		isBoltActionSniper(activeWeapon),
		currentZoom,
		currentResumeZoom,
		currentTick,
		tickRate,
		currentButtons,
	)
}

func stepSniperScopeState(playerName string, weaponID int64, isScopedWeapon, isBoltAction bool, currentZoom int, currentResumeZoom bool, currentTick int, tickRate float64, currentButtons int32) int32 {
	if !isScopedWeapon {
		delete(playerScopeStates, playerName)
		return 0
	}

	prev, exists := playerScopeStates[playerName]
	if !exists || prev.weaponID != weaponID {
		playerScopeStates[playerName] = sniperScopeState{
			weaponID:  weaponID,
			zoomLevel: currentZoom,
		}
		return 0
	}

	var attack2 int32
	shotUnscopedTick := prev.shotUnscopedTick
	maxAutoRescopeTicks := int(math.Round(tickRate * 2.2))

	if currentZoom != prev.zoomLevel {
		isShotUnscope := currentZoom == 0 && (currentResumeZoom || (currentButtons&IN_ATTACK != 0 && isBoltAction))
		isAutoRescope := prev.zoomLevel == 0 && currentZoom > 0 &&
			shotUnscopedTick > 0 && currentTick-shotUnscopedTick <= maxAutoRescopeTicks

		switch {
		case isShotUnscope:
			shotUnscopedTick = currentTick
		case isAutoRescope:
			shotUnscopedTick = 0
		default:
			attack2 = IN_ATTACK2
			shotUnscopedTick = 0
		}
	} else if shotUnscopedTick > 0 && currentTick-shotUnscopedTick > maxAutoRescopeTicks {
		shotUnscopedTick = 0
	}

	playerScopeStates[playerName] = sniperScopeState{
		weaponID:         weaponID,
		zoomLevel:        currentZoom,
		shotUnscopedTick: shotUnscopedTick,
	}
	return attack2
}

// Start preserves the former one-mode entry point for Go callers.
func Start(filePath string) error {
	return Run(filePath, Options{Mode: ModePreGame})
}

// StartWithOptions makes a complete and isolated pass for one bot_replay mode.
func StartWithOptions(filePath string, opts Options) (runErr error) {
	if opts.Mode != ModePreGame && opts.Mode != ModeFull {
		return fmt.Errorf("StartWithOptions requires pregame or full, got %q", opts.Mode)
	}
	if opts.OutputRoot == "" {
		opts.OutputRoot = "output"
	}
	defer func() {
		if r := recover(); r != nil {
			ilog.ErrorLogger.Printf("解析过程发生严重错误: %v", r)
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			ilog.ErrorLogger.Printf("堆栈信息:\n%s", buf[:n])
			runErr = fmt.Errorf("demo parsing panic: %v", r)
		}
	}()

	iFile, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open demo %q: %w", filePath, err)
	}
	defer iFile.Close()

	iParser := dem.NewParser(iFile)
	defer iParser.Close()
	header, err := iParser.ParseHeader()
	if err != nil {
		return fmt.Errorf("parse demo header: %w", err)
	}

	demoFileName := filepath.Base(filePath)
	demoName := strings.TrimSuffix(demoFileName, filepath.Ext(demoFileName))
	mapName := header.MapName
	if opts.MapName != "" {
		mapName = opts.MapName
	}
	if mapName == "" {
		return fmt.Errorf("demo header has no map name; pass -map")
	}

	stage, finalDir, err := stageModeOutput(opts.OutputRoot, opts.Mode, mapName, demoName)
	if err != nil {
		return fmt.Errorf("prepare output directory: %w", err)
	}
	defer os.RemoveAll(stage)
	outputBaseDir = stage

	if opts.Mode == ModePreGame {
		recordMode = "late_start"
	} else {
		recordMode = "full"
	}
	encoder.Reset()
	encoder.SetSaveDir(outputBaseDir)
	frameRateDetected = false
	detectedTickRate, detectedFrameRate, timeScaleFactor = 128, 128, 1
	needInterpolation = false
	playerLastFrame = make(map[string]*PlayerLastFrame)
	playerLastKeyframeTick = make(map[string]int)
	bufWeaponMap = make(map[string]int32)
	ilog.InfoLogger.Printf("转换模式=%s, 地图=%s, 输出目录=%s", opts.Mode, mapName, finalDir)

	// 初始化全局变量
	allRoundsFreezeInfo = make([]string, 0)
	allFreezeDurations = make([]float64, 0)
	allPurchaseData = make(AllRoundsPurchaseData)
	allMoneyData = &MoneyData{RoundMoney: make(map[string]map[string]map[string]int, 30)}
	rawMoneyData = &MoneyData{RoundMoney: make(map[string]map[string]map[string]int, 30)}
	weaponTracker = NewWeaponTracker()
	allC4Holders = make([]C4HolderInfo, 0)
	allC4States = make([]C4StateInfo, 0)
	allBombPlants = make([]BombPlantInfo, 0)
	pendingBombPlant = nil
	allBuyDrops = make([]BuyDropRecord, 0)
	allWeaponDrops = make([]WeaponDropRecord, 0)
	allRoundsSpawns = make([]RoundSpawnData, 0)
	recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
	pendingWeaponDrops = make(map[string][]int)
	purchaseObservation = make(map[uint64]purchaseObservationState)
	moneySpendEvidenceByPlayer = make(map[uint64][]moneySpendEvidence)
	recentInferredPurchases = make(map[rawPurchaseKey]inferredPurchaseEvidence)
	pendingInventoryAdditions = make(map[uint64][]inventoryAdditionEvidence)
	allPlayersInfo = make(map[string]*PlayerInfo)
	playerInfoFirstRound = make(map[string]int)
	allChatMessages = make([]ChatMessage, 0)
	pendingFreezeRecords = make(map[int]pendingFreezeRecord)
	buttonTickMap = make(map[TickPlayer]int32, 1000)
	grenadeFireEvidenceByPlayer = make(map[string][]grenadeFireEvidence)
	playerScopeStates = make(map[string]sniperScopeState)
	recentPickups = make(map[TickPlayer]int)

	var (
		roundNum     = 0
		currentRound *RoundInfo
		roundDetect  = newRoundDetector()
		phaseAudit   = newPhaseTracker(opts.Mode, mapName, demoName)
		entityAudit  = newEntityEquipmentAudit()
		recErrors    []error
	)

	applyRoundDecision := func(decision roundStartDecision) {
		if decision.ResetMatch {
			phaseAudit.resetSession(decision.Reason)
			entityAudit = newEntityEquipmentAudit()
			ilog.WarningLogger.Printf("检测到比赛重启，清理此前候选/已确认回合: %s", decision.Reason)
			resetDetectedMatchData()
			currentRound = nil
			roundNum = 0
			return
		}
		if decision.ConfirmRound > 0 {
			phaseAudit.confirm(decision.ConfirmRound)
			confirmRoundData(decision.ConfirmRound)
			ilog.InfoLogger.Printf("确认正式回合 round%d", decision.ConfirmRound)
		}
		if decision.DiscardRound > 0 {
			phaseAudit.discard(decision.DiscardRound, decision.Reason)
			entityAudit.discardRound(decision.DiscardRound)
			discardRoundData(decision.DiscardRound)
			ilog.WarningLogger.Printf("丢弃未进入正式计分的候选回合 round%d: %s", decision.DiscardRound, decision.Reason)
		}
	}

	// 帧率检测
	detectActualFrameRate(iParser)

	// FrameDone 每帧处理
	iParser.RegisterEventHandler(func(e events.FrameDone) {
		defer func() {
			if r := recover(); r != nil {
				recErrors = append(recErrors, fmt.Errorf("FrameDone tick %d: %v", iParser.GameState().IngameTick(), r))
			}
		}()

		gs := iParser.GameState()
		currentTick := gs.IngameTick()
		phaseAudit.observeWarmup(gs.IsWarmupPeriod(), currentTick)

		if currentRound == nil {
			return
		}

		if recordMode == "late_start" {
			if currentTick < currentRound.freezetimeStart {
				return
			}
		}

		Players := getAllPlayers(gs)
		if len(Players) == 0 {
			return
		}

		for _, player := range Players {
			if player == nil {
				continue
			}

			inBuyWindow := currentRound.inFreezeTime || (currentRound.buyTimeEnd > 0 && currentTick <= currentRound.buyTimeEnd)
			roundTime, liveTime := getRoundTimes(currentRound, currentTick, iParser.TickRate())
			observePurchaseState(player, currentRound.roundNum, currentTick, roundTime, liveTime, inBuyWindow, currentRoundPurchases)

			if !player.IsAlive() {
				delete(playerScopeStates, player.Name)
				continue
			}

			func() {
				defer func() {
					if r := recover(); r != nil {
						recErrors = append(recErrors, fmt.Errorf("player frame tick %d: %v", currentTick, r))
					}
				}()

				steamID := player.SteamID64
				var addonButton int32 = 0

				if val, ok := buttonTickMap[TickPlayer{currentTick, steamID}]; ok {
					addonButton = val
				}

				activeWeapon := player.ActiveWeapon()
				addonButton |= updateSniperScopeButton(player, activeWeapon, currentTick, iParser.TickRate(), addonButton)

				if err := parsePlayerFrame(player, addonButton, currentTick, iParser.TickRate(), false); err != nil {
					recErrors = append(recErrors, err)
				}
			}()
		}
	})

	// 武器物品事件

	// ItemPickup
	iParser.RegisterEventHandler(func(e events.ItemPickup) {
		gs := iParser.GameState()

		if currentRound == nil || e.Player == nil || e.Weapon == nil {
			return
		}

		currentTick := gs.IngameTick()
		steamID := e.Player.SteamID64
		entityAudit.observe(currentRound.roundNum, currentTick, "item_pickup", e.Player, e.Weapon)

		// 记录拾取的槽位
		key := TickPlayer{currentTick, steamID}
		recentPickups[key] = getWeaponSlot(e.Weapon.Type)

		// The event proves an item was obtained, not that USE was pressed.
		// Most CS:GO ground pickups are automatic. Keep ownership evidence
		// without inventing input that could operate doors or bomb targets.
		weaponTracker.IsPickupFromGround(e.Weapon, steamID)
		if !weaponTracker.HasSeenWeapon(e.Weapon) {
			weaponTracker.RegisterExistingWeapon(e.Weapon)
		}
	})

	// ItemDrop
	iParser.RegisterEventHandler(func(e events.ItemDrop) {
		gs := iParser.GameState()

		if currentRound == nil || e.Player == nil || e.Weapon == nil {
			return
		}

		currentTick := gs.IngameTick()
		weaponType := e.Weapon.Type
		steamID := e.Player.SteamID64
		entityAudit.observe(currentRound.roundNum, currentTick, "item_drop", e.Player, e.Weapon)

		if isGrenadeType(weaponType) {
			return
		}

		// 保持现有 REC 逻辑：回合开始1秒内的丢弃不写入回放。
		if currentRound != nil && currentTick < currentRound.dropAllowedTick {
			weaponTracker.RegisterDrop(e.Weapon, steamID)
			return
		}

		// late_start：只追踪武器状态
		if recordMode == "late_start" {
			weaponTracker.RegisterDrop(e.Weapon, steamID)

			// 生成丢弃按键
			if e.Player.IsAlive() {
				key := TickPlayer{currentTick, steamID}
				droppedWeaponSlot := getWeaponSlot(weaponType)

				isAutoReplace := false
				if pickedSlot, exists := recentPickups[key]; exists {
					if pickedSlot == droppedWeaponSlot {
						isAutoReplace = true
					}
				}

				if !isAutoReplace {
					dropButton := encodeDropButton(droppedWeaponSlot)
					if existingButtons, ok := buttonTickMap[key]; ok {
						buttonTickMap[key] = existingButtons | dropButton
					} else {
						buttonTickMap[key] = dropButton
					}
				}
			}
			return
		}

		weaponTracker.RegisterDrop(e.Weapon, steamID)

		// 丢弃按键生成
		if e.Player.IsAlive() {
			key := TickPlayer{currentTick, steamID}
			droppedWeaponSlot := getWeaponSlot(weaponType)

			isAutoReplace := false
			if pickedSlot, exists := recentPickups[key]; exists {
				if pickedSlot == droppedWeaponSlot {
					isAutoReplace = true
				}
			}

			isBuyDrop := false
			if !isAutoReplace && weaponTracker.IsNewWeapon(e.Weapon) {
				if e.Player.IsInBuyZone() && currentRound != nil {
					if currentRound.inFreezeTime || currentTick <= currentRound.buyTimeEnd {
						isBuyDrop = true
					}
				}
			}

			if !isAutoReplace && !isBuyDrop {
				dropButton := encodeDropButton(droppedWeaponSlot)
				if existingButtons, ok := buttonTickMap[key]; ok {
					buttonTickMap[key] = existingButtons | dropButton
				} else {
					buttonTickMap[key] = dropButton
				}
			}
		}
	})

	// 直接读取原始 CS:GO 物品事件。
	// demoinfocs 的 ItemPickup / ItemDrop 会尝试从当前库存反查 Equipment，
	// 对“购买后直接丢给队友”这种从未真正进入玩家库存的武器并不可靠。
	iParser.RegisterEventHandler(func(e events.GenericGameEvent) {
		if currentRound == nil {
			return
		}
		if e.Name != "item_purchase" && e.Name != "item_pickup" && e.Name != "item_remove" {
			return
		}

		userIDValue, ok := e.Data["userid"]
		if !ok || userIDValue == nil {
			return
		}
		gs := iParser.GameState()
		player := gs.Participants().AllByUserID()[int(userIDValue.GetValShort())]
		if player == nil {
			return
		}

		currentTick := gs.IngameTick()
		roundTime, liveTime := getRoundTimes(currentRound, currentTick, iParser.TickRate())

		switch e.Name {
		case "item_purchase":
			phaseAudit.purchase()
			weaponValue, exists := e.Data["weapon"]
			if !exists || weaponValue == nil {
				return
			}
			item := normalizeEventItemName(weaponValue.GetValString())
			if item == "" {
				return
			}

			rememberRawPurchase(currentRound.roundNum, player, item, currentTick, roundTime, liveTime)
			appendPurchaseRecord(currentRoundPurchases, player, item, ActionPurchase, roundTime)

			// Preserve raw purchase events. In PreGame mode the initial inventory
			// is the observed freeze-end snapshot, not a later purchase or donation.

		case "item_remove":
			itemValue, exists := e.Data["item"]
			if !exists || itemValue == nil {
				return
			}
			item := normalizeEventItemName(itemValue.GetValString())
			if item == "" {
				return
			}
			inBuyWindow := currentRound.inFreezeTime || currentTick <= currentRound.buyTimeEnd
			before := len(allWeaponDrops)
			recordRawWeaponDrop(currentRound.roundNum, player, item, currentTick, roundTime, liveTime, inBuyWindow)
			if len(allWeaponDrops) > before && currentRound.inFreezeTime {
				drop := &allWeaponDrops[len(allWeaponDrops)-1]
				switch drop.Detection {
				case "right_click_buy_drop":
					// 已由金钱扣款记录成 buy_dropped，避免重复追加。
				case "direct_buy_drop_candidate":
					// 有原始 item_purchase 的 Demo：将刚才的 purchased 改成 buy_dropped。
					replaceRecentPurchaseWithBuyDrop(currentRoundPurchases, drop.Team, drop.PlayerName, item, drop.PurchaseTimeFromRoundStart)
				default:
					// 普通丢弃或“先买后手动丢”都保留真实丢弃时间。
					appendPurchaseRecord(currentRoundPurchases, player, item, ActionDrop, roundTime)
				}
			}

		case "item_pickup":
			itemValue, exists := e.Data["item"]
			if !exists || itemValue == nil {
				return
			}
			item := normalizeEventItemName(itemValue.GetValString())
			if item == "" {
				return
			}
			wasPurchase, matchedDrop := recordRawWeaponPickup(player, item, currentRound.roundNum, currentTick, roundTime, liveTime)
			if matchedDrop && !wasPurchase && currentRound.inFreezeTime {
				appendPurchaseRecord(currentRoundPurchases, player, item, ActionPickup, roundTime)
			}
		}
	})

	// WeaponFire
	iParser.RegisterEventHandler(func(e events.WeaponFire) {
		if currentRound != nil && e.Weapon != nil {
			phaseAudit.fire(e.Weapon.Type)
		}
		gs := iParser.GameState()

		if currentRound == nil || e.Shooter == nil {
			return
		}

		currentTick := gs.IngameTick()
		steamID := e.Shooter.SteamID64
		if e.Weapon != nil && isGrenadeType(e.Weapon.Type) {
			id := int32(WeaponStr2ID(e.Weapon.String()))
			// Demo Bots may all have SteamID64 == 0, but names have already
			// been checked unique within a round for the REC encoder.
			grenadeFireEvidenceByPlayer[e.Shooter.Name] = append(
				grenadeFireEvidenceByPlayer[e.Shooter.Name],
				grenadeFireEvidence{Tick: currentTick, WeaponID: id},
			)
			return
		}
		key := TickPlayer{currentTick, steamID}

		if existingButtons, ok := buttonTickMap[key]; ok {
			buttonTickMap[key] = existingButtons | IN_ATTACK
		} else {
			buttonTickMap[key] = IN_ATTACK
		}
	})

	// PlayerJump
	iParser.RegisterEventHandler(func(e events.Kill) {
		if currentRound != nil && e.Weapon != nil {
			phaseAudit.kill(e.Weapon.Type)
		}
	})
	iParser.RegisterEventHandler(func(e events.PlayerHurt) {
		if currentRound != nil && e.Attacker != nil && e.Weapon != nil {
			phaseAudit.hurt(e.Weapon.Type)
		}
	})
	iParser.RegisterEventHandler(func(events.MatchStart) {
		phaseAudit.matchStart(iParser.GameState().IngameTick())
	})
	iParser.RegisterEventHandler(func(e events.MatchStartedChanged) {
		if e.NewIsStarted {
			phaseAudit.matchStart(iParser.GameState().IngameTick())
		}
	})
	iParser.RegisterEventHandler(func(e events.IsWarmupPeriodChanged) {
		phaseAudit.observeWarmup(e.NewIsWarmupPeriod, iParser.GameState().IngameTick())
	})

	// PlayerJump
	iParser.RegisterEventHandler(func(e events.PlayerJump) {
		gs := iParser.GameState()

		if currentRound == nil || e.Player == nil {
			return
		}

		currentTick := gs.IngameTick()
		key := TickPlayer{currentTick, e.Player.SteamID64}

		if existingButtons, ok := buttonTickMap[key]; ok {
			buttonTickMap[key] = existingButtons | IN_JUMP
		} else {
			buttonTickMap[key] = IN_JUMP
		}
	})

	// USE事件

	// C4持有者事件。HLTV Demo 中回合边界的 Bomb.Carrier 有时尚未同步，
	// 因此在冻结阶段直接跟踪 bomb_pickup / bomb_dropped，冻结结束时再用
	// GameState.Bomb().Carrier 做最终校验。
	iParser.RegisterEventHandler(func(e events.BombPickup) {
		if currentRound == nil || !currentRound.inFreezeTime || e.Player == nil {
			return
		}
		setC4Holder(currentRound.roundNum, e.Player)
	})

	iParser.RegisterEventHandler(func(e events.BombDropped) {
		if currentRound == nil || !currentRound.inFreezeTime {
			return
		}
		clearC4Holder(currentRound.roundNum)
	})

	// 拆弹开始
	iParser.RegisterEventHandler(func(e events.BombDefuseStart) {
		if e.Player == nil {
			return
		}

		gs := iParser.GameState()
		if currentRound == nil {
			return
		}

		currentTick := gs.IngameTick()
		key := TickPlayer{currentTick, e.Player.SteamID64}

		if existingButtons, ok := buttonTickMap[key]; ok {
			buttonTickMap[key] = existingButtons | IN_USE
		} else {
			buttonTickMap[key] = IN_USE
		}
	})

	// 安装炸弹
	iParser.RegisterEventHandler(func(e events.BombPlantBegin) {
		if e.Player == nil {
			return
		}

		gs := iParser.GameState()
		if currentRound == nil {
			return
		}

		currentTick := gs.IngameTick()
		key := TickPlayer{currentTick, e.Player.SteamID64}
		if currentRound != nil {
			beginRoundTime, beginLiveTime := getRoundTimes(currentRound, currentTick, iParser.TickRate())
			pendingBombPlant = &BombPlantInfo{
				Round:                   currentRound.roundNum,
				PlayerName:              e.Player.Name,
				Site:                    getBombsiteName(e.Site),
				BeginTick:               currentTick,
				PlantTick:               -1,
				BeginTimeFromRoundStart: beginRoundTime,
				PlantTimeFromRoundStart: -1,
				BeginTimeAfterFreeze:    beginLiveTime,
				PlantTimeAfterFreeze:    -1,
			}
		}

		if existingButtons, ok := buttonTickMap[key]; ok {
			buttonTickMap[key] = existingButtons | IN_USE
		} else {
			buttonTickMap[key] = IN_USE
		}
	})

	iParser.RegisterEventHandler(func(e events.BombPlantAborted) {
		if pendingBombPlant == nil || e.Player == nil {
			return
		}
		if pendingBombPlant.PlayerName == e.Player.Name {
			pendingBombPlant = nil
		}
	})

	iParser.RegisterEventHandler(func(e events.BombPlanted) {
		gs := iParser.GameState()
		if currentRound == nil {
			return
		}

		currentTick := gs.IngameTick()
		plantRoundTime, plantLiveTime := getRoundTimes(currentRound, currentTick, iParser.TickRate())

		plant := BombPlantInfo{
			Round:                   currentRound.roundNum,
			Site:                    getBombsiteName(e.Site),
			BeginTick:               -1,
			PlantTick:               currentTick,
			BeginTimeFromRoundStart: -1,
			PlantTimeFromRoundStart: plantRoundTime,
			BeginTimeAfterFreeze:    -1,
			PlantTimeAfterFreeze:    plantLiveTime,
		}
		if e.Player != nil {
			plant.PlayerName = e.Player.Name
		}

		if pendingBombPlant != nil && pendingBombPlant.Round == currentRound.roundNum {
			plant.BeginTick = pendingBombPlant.BeginTick
			plant.BeginTimeFromRoundStart = pendingBombPlant.BeginTimeFromRoundStart
			plant.BeginTimeAfterFreeze = pendingBombPlant.BeginTimeAfterFreeze
			if plant.PlayerName == "" {
				plant.PlayerName = pendingBombPlant.PlayerName
			}
			if plant.Site == "Unknown" {
				plant.Site = pendingBombPlant.Site
			}
		}

		allBombPlants = append(allBombPlants, plant)
		pendingBombPlant = nil
	})

	// 救援人质
	iParser.RegisterEventHandler(func(e events.HostageRescued) {
		if e.Player == nil {
			return
		}

		gs := iParser.GameState()
		if currentRound == nil {
			return
		}

		currentTick := gs.IngameTick()
		key := TickPlayer{currentTick, e.Player.SteamID64}

		if existingButtons, ok := buttonTickMap[key]; ok {
			buttonTickMap[key] = existingButtons | IN_USE
		} else {
			buttonTickMap[key] = IN_USE
		}
	})

	// 回合事件
	startCandidateRound := func(gs dem.GameState, currentTick int, source string) bool {
		phaseAudit.observeWarmup(gs.IsWarmupPeriod(), currentTick)
		if gs.IsWarmupPeriod() {
			ilog.InfoLogger.Printf("忽略热身阶段回合边界 (tick=%d)", currentTick)
			return false
		}
		score := getTotalScore(gs)
		decision := roundDetect.onRoundBoundary(score, currentTick)
		applyRoundDecision(decision)
		if !decision.Accept {
			return false
		}

		roundNum = decision.LogicalRound
		phaseAudit.begin(roundNum, currentTick)

		ilog.InfoLogger.Printf("====================================")
		ilog.InfoLogger.Printf("候选回合 %d 开始 [%s] (比分总和: %d)", roundNum, source, score)

		tickRate := iParser.TickRate()
		dropDelayTicks := int(tickRate * 1.0)

		recordStartTick := currentTick
		if recordMode == "late_start" {
			ilog.InfoLogger.Printf("  录制模式: late_start, 将在冻结结束时精确裁剪到前 %.1f 秒", lateStartOffset)
		}

		currentRound = &RoundInfo{
			roundNum:        roundNum,
			freezetimeStart: currentTick,
			freezetimeEnd:   currentTick,
			inFreezeTime:    true,
			isHalftime:      false,
			started:         true,
			dropAllowedTick: currentTick + dropDelayTicks,
			recordStartTick: recordStartTick,
		}

		currentRoundPurchases = &RoundPurchaseData{
			T:  make(map[string]*PlayerPurchaseData),
			CT: make(map[string]*PlayerPurchaseData),
		}
		allPurchaseData[fmt.Sprintf("round%d", roundNum)] = currentRoundPurchases

		weaponTracker = NewWeaponTracker()
		recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
		pendingWeaponDrops = make(map[string][]int)
		purchaseObservation = make(map[uint64]purchaseObservationState)
		moneySpendEvidenceByPlayer = make(map[uint64][]moneySpendEvidence)
		recentInferredPurchases = make(map[rawPurchaseKey]inferredPurchaseEvidence)
		pendingInventoryAdditions = make(map[uint64][]inventoryAdditionEvidence)
		grenadeFireEvidenceByPlayer = make(map[string][]grenadeFireEvidence)
		pendingBombPlant = nil
		playerScopeStates = make(map[string]sniperScopeState)

		Players := getAllPlayers(gs)
		seenNames := make(map[string]uint64, len(Players))
		for _, player := range Players {
			if player == nil {
				continue
			}
			if previousID, exists := seenNames[player.Name]; exists {
				recErrors = append(recErrors, fmt.Errorf(
					"round %d contains duplicate replay name %q (SteamIDs %d and %d); cannot safely key REC by name",
					roundNum, player.Name, previousID, player.SteamID64))
			} else {
				seenNames[player.Name] = player.SteamID64
			}
		}
		for _, player := range Players {
			if player != nil {
				for _, weapon := range player.Weapons() {
					weaponTracker.RegisterExistingWeapon(weapon)
				}
				if err := parsePlayerInitFrame(player, currentTick); err != nil {
					recErrors = append(recErrors, err)
				}
				recordPlayerStartMoney(player, roundNum)
				recordPlayerInfo(player, roundNum)
				initializePlayerInRound(player, currentRoundPurchases)
				initializePurchaseObservation(player, roundNum)
			}
		}

		// 尽早记录出生点和C4；冻结结束时还会再刷新一次，避免首回合事件缺失导致记录为空。
		recordPlayerSpawns(&gs, roundNum)
		detectC4Holder(&gs, roundNum)
		recordC4State(&gs, roundNum, "round_start")

		ilog.InfoLogger.Printf("  已初始化 %d 名玩家", len(Players))
		return true
	}

	// RoundStart
	iParser.RegisterEventHandler(func(e events.RoundStart) {
		gs := iParser.GameState()
		currentTick := gs.IngameTick()
		startCandidateRound(gs, currentTick, "RoundStart")
	})

	// Some community demos miss the first RoundStart or deliver it after the
	// GameRules state has already moved on. Freeze-time start is a safe fallback
	// because invalid warmup / knife candidates are rolled back later.
	iParser.RegisterEventHandler(func(e events.RoundFreezetimeChanged) {
		if !e.NewIsFreezetime || currentRound != nil {
			return
		}
		gs := iParser.GameState()
		startCandidateRound(gs, gs.IngameTick(), "FreezeTimeStart fallback")
	})

	// RoundFreezetimeEnd
	iParser.RegisterEventHandler(func(e events.RoundFreezetimeEnd) {
		gs := iParser.GameState()

		if currentRound == nil {
			return
		}

		if currentRound != nil {
			currentTick := gs.IngameTick()

			currentRound.freezetimeEnd = currentTick
			currentRound.inFreezeTime = false

			tickRate := iParser.TickRate()

			if recordMode == "late_start" {
				offsetTicks := int(tickRate * lateStartOffset)
				actualStartTick := currentTick - offsetTicks

				Players := getAllPlayers(gs)
				trimmedCount := 0

				// 记录冻结结束时的装备作为基础
				for _, player := range Players {
					if player == nil {
						continue
					}

					// 裁剪帧数据
					if trimFramesFromTick(player.Name, player.SteamID64, actualStartTick, iParser.TickRate()) {
						if frames := encoder.PlayerFramesMap[player.Name]; len(frames) > 0 {
							encoder.SetInitialFrame(player.Name, frames[0])
						}
						trimmedCount++
					}

					// 记录冻结结束时的最终装备
					var teamMap map[string]*PlayerPurchaseData
					if player.Team == common.TeamTerrorists {
						teamMap = currentRoundPurchases.T
					} else if player.Team == common.TeamCounterTerrorists {
						teamMap = currentRoundPurchases.CT
					}

					if teamMap != nil {
						var prior []PurchaseRecord
						if old := teamMap[player.Name]; old != nil {
							prior = old.Purchases
						}
						teamMap[player.Name] = &PlayerPurchaseData{
							InitialInventory:      getFinalInventory(player),
							Purchases:             prior,
							FreezetimeEndGrenades: []string{},
						}
					}
				}

				currentRound.recordStartTick = actualStartTick
				ilog.InfoLogger.Printf("  精确裁剪完成: 保留冻结结束前 %.1f 秒的数据 (%d ticks, %d 名玩家)",
					lateStartOffset, offsetTicks, trimmedCount)
			}

			extendTicks := int(tickRate * 20)
			currentRound.buyTimeEnd = currentTick + extendTicks

			ilog.InfoLogger.Printf("回合 %d 冻结时间结束", currentRound.roundNum)

			if recordMode != "late_start" {
				recordPlayersGrenades(&gs, currentRoundPurchases)
			}

			recordPlayerSpawns(&gs, currentRound.roundNum)
			detectC4Holder(&gs, currentRound.roundNum)
			recordC4State(&gs, currentRound.roundNum, "freeze_end")
		}
	})

	// RoundEnd
	iParser.RegisterEventHandler(func(e events.RoundEnd) {
		gs := iParser.GameState()
		currentTick := gs.IngameTick()

		if currentRound == nil {
			ilog.InfoLogger.Printf("收到 RoundEnd 但 currentRound 为 nil")
			return
		}

		currentRound.roundEnd = currentTick
		phaseAudit.end(currentTick)

		if recordMode != "late_start" {
			freezeDuration := getAdjustedTime(currentRound.freezetimeEnd-currentRound.freezetimeStart, iParser.TickRate())

			if currentRound.isHalftime {
				freezeInfo := fmt.Sprintf("HALFTIME:%d", currentRound.roundNum)
				pendingFreezeRecords[currentRound.roundNum] = pendingFreezeRecord{Info: freezeInfo}
			} else {
				freezeInfo := fmt.Sprintf("round%d: %.2f秒", currentRound.roundNum, freezeDuration)
				pendingFreezeRecords[currentRound.roundNum] = pendingFreezeRecord{
					Info:        freezeInfo,
					Duration:    freezeDuration,
					HasDuration: true,
				}
			}
		}

		ilog.InfoLogger.Printf("回合 %d 结束", currentRound.roundNum)

		// 金钱调整
		adjustMoneyForInitialInventory(currentRoundPurchases, currentRound.roundNum)

		// 保存录像
		Players := getAllPlayers(gs)
		savedCount := 0
		for _, player := range Players {
			if player != nil {
				frameCount := len(encoder.PlayerFramesMap[player.Name])
				if frameCount == 0 {
					continue
				}
				interpolateFrames(player.Name, player.SteamID64, targetFrameRate, iParser.TickRate())
				// Align the final encoded first frame with BOTH mode headers.
				synchronizeRECHeader(player.Name)
				for _, fire := range grenadeFireEvidenceByPlayer[player.Name] {
					if !reconstructGrenadeThrow(encoder.PlayerFramesMap[player.Name], fire.Tick, fire.WeaponID, iParser.TickRate()) {
						ilog.WarningLogger.Printf("cannot reconstruct selected grenade press/release (round=%d tick=%d)", currentRound.roundNum, fire.Tick)
					}
				}
				if err := saveToRecFile(player, int32(currentRound.roundNum)); err != nil {
					recErrors = append(recErrors, err)
				} else {
					savedCount++
				}
			}
		}

		ilog.InfoLogger.Printf("  已保存 %d 个玩家录像到: %s/round%d/", savedCount, outputBaseDir, currentRound.roundNum)

		buttonTickMap = make(map[TickPlayer]int32, 1000)
		grenadeFireEvidenceByPlayer = make(map[string][]grenadeFireEvidence)
		recentPickups = make(map[TickPlayer]int)

		ilog.InfoLogger.Printf("  已清理按键映射和临时数据")

		roundDetect.onRoundEnd()
		currentRound = nil
	})

	// GameHalfEnded 半场结束
	iParser.RegisterEventHandler(func(e events.GameHalfEnded) {
		if currentRound == nil {
			return
		}

		if currentRound != nil {
			currentRound.isHalftime = true
		}
	})

	// ChatMessage 聊天消息
	iParser.RegisterEventHandler(func(e events.ChatMessage) {
		gs := iParser.GameState()

		if currentRound == nil {
			return
		}

		if recordMode == "late_start" {
			return
		}

		if !currentRound.started {
			return
		}

		currentTick := gs.IngameTick()
		chatTime := getAdjustedTime(currentTick-currentRound.freezetimeStart, iParser.TickRate())

		teamName := "Unknown"
		var sender *common.Player

		allPlayers := getAllPlayers(gs)
		for _, player := range allPlayers {
			if player != nil && player.Name == e.Sender.Name {
				sender = player
				break
			}
		}

		if sender != nil {
			switch sender.Team {
			case common.TeamTerrorists:
				teamName = "T"
			case common.TeamCounterTerrorists:
				teamName = "CT"
			case common.TeamSpectators:
				teamName = "Spectator"
			default:
				teamName = "Unknown"
			}
		}

		chatMsg := ChatMessage{
			Round:      currentRound.roundNum,
			Time:       chatTime,
			PlayerName: e.Sender.Name,
			Team:       teamName,
			Message:    e.Text,
			IsTeamChat: !e.IsChatAll,
		}

		allChatMessages = append(allChatMessages, chatMsg)
	})

	err = iParser.ParseToEnd()
	if err != nil {
		return fmt.Errorf("parse demo frames: %w", err)
	}
	if !frameRateDetected {
		// Short or partial demos may never collect 500 frame samples.
		// Save a clearly-labelled header estimate rather than omitting demo_info.
		detectedTickRate = iParser.TickRate()
		detectedFrameRate = header.FrameRate()
		if detectedFrameRate <= 0 {
			detectedFrameRate = detectedTickRate
		}
		if detectedTickRate > 0 {
			timeScaleFactor = detectedFrameRate / detectedTickRate
		}
		saveDemoInfo()
	}

	finalState := iParser.GameState()
	finalDecision := roundDetect.finalize(getTotalScore(finalState))
	applyRoundDecision(finalDecision)
	phaseAudit.finish(finalState.IngameTick())
	if err := phaseAudit.save(outputBaseDir); err != nil {
		return err
	}

	saveFreezeTimeInfo()

	ilog.InfoLogger.Println("\n开始保存购买数据...")
	for roundKey, roundData := range allPurchaseData {
		if recordMode == "late_start" {
			ilog.InfoLogger.Printf("  %s: T方 %d 名玩家装备快照, CT方 %d 名玩家装备快照",
				roundKey, len(roundData.T), len(roundData.CT))
			continue
		}
		tTotal := 0
		ctTotal := 0
		for _, pdata := range roundData.T {
			tTotal += len(pdata.Purchases)
		}
		for _, pdata := range roundData.CT {
			ctTotal += len(pdata.Purchases)
		}
		ilog.InfoLogger.Printf("  %s: T方 %d 条记录, CT方 %d 条记录", roundKey, tTotal, ctTotal)
	}

	err = savePurchaseData(allPurchaseData)
	if err != nil {
		ilog.ErrorLogger.Printf("保存购买数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("购买数据已保存到: %s/purchases.json (优化版)", outputBaseDir)
		ilog.InfoLogger.Printf("原始购买数据已保存到: %s/purchases_raw.json", outputBaseDir)
	}

	ilog.InfoLogger.Println("\n开始保存金钱数据...")
	err = saveMoneyData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存金钱数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("金钱数据已保存到: %s/money.json", outputBaseDir)
	}
	err = saveRawMoneyData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存原始金钱数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("原始金钱数据已保存到: %s/money_raw.json", outputBaseDir)
	}

	ilog.InfoLogger.Println("\n开始保存C4持有者数据...")
	err = saveC4HolderData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存C4数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("C4数据已保存到: %s/c4_holders.json", outputBaseDir)
	}
	err = saveC4StateData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存C4状态数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("C4完整状态已保存到: %s/c4_states.json", outputBaseDir)
	}

	ilog.InfoLogger.Println("\n开始保存下包数据...")
	err = saveBombPlantData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存下包数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("下包数据已保存到: %s/bomb_plants.json", outputBaseDir)
	}

	ilog.InfoLogger.Println("\n开始保存购买丢弃数据...")
	err = saveBuyDropData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存购买丢弃数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("购买丢弃数据已保存到: %s/buy_drops.json", outputBaseDir)
	}

	ilog.InfoLogger.Println("\n开始保存原始物品移除数据...")
	err = saveItemRemovalData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存物品移除数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("物品移除数据已保存到: %s/item_removals.json (共 %d 条)", outputBaseDir, len(allWeaponDrops))
	}

	ilog.InfoLogger.Println("\n开始保存已确认的武器转移数据...")
	err = saveWeaponTransferData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存武器转移数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("武器转移数据已保存到: %s/weapon_transfers.json (共 %d 条，其中购买阶段 %d 条)",
			outputBaseDir, countWeaponTransfers(), len(allBuyDrops))
	}

	// The existing weapon_transfers.json uses time/class/team heuristics. Do
	// not confuse it with verified same-entity possession changes: the latter
	// are exported separately and never force mutations of live game weapons.
	entityEvidence, entityErr := entityAudit.write(
		filepath.Join(outputBaseDir, "entity_equipment_evidence.json"),
		mapName, demoName, string(opts.Mode))
	if entityErr != nil {
		return fmt.Errorf("save equipment entity evidence: %w", entityErr)
	}
	ilog.InfoLogger.Printf("装备实体观察=%d，枪械转移=%d，C4转移=%d，未配对丢弃=%d，未配对拾取=%d",
		len(entityEvidence.Observations), entityEvidence.WeaponTransfers, entityEvidence.ObjectiveTransfers,
		entityEvidence.UnpairedDrops, entityEvidence.UnpairedPickups)

	ilog.InfoLogger.Println("\n开始保存玩家信息数据...")
	err = savePlayersInfo()
	if err != nil {
		ilog.ErrorLogger.Printf("保存玩家信息失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("玩家信息已保存到: %s/players_info.json", outputBaseDir)
	}

	if recordMode != "late_start" {
		ilog.InfoLogger.Println("\n开始保存聊天数据...")
		err = saveChatData()
		if err != nil {
			ilog.ErrorLogger.Printf("保存聊天数据失败: %s\n", err.Error())
		} else {
			ilog.InfoLogger.Printf("聊天数据已保存到: %s/chat.json", outputBaseDir)
			ilog.InfoLogger.Printf("共记录 %d 条聊天消息", len(allChatMessages))
		}
	}

	ilog.InfoLogger.Println("\n开始保存出生点数据...")
	err = saveSpawnData()
	if err != nil {
		ilog.ErrorLogger.Printf("保存出生点数据失败: %s\n", err.Error())
	} else {
		ilog.InfoLogger.Printf("出生点数据已保存到: %s/spawns.json", outputBaseDir)
		ilog.InfoLogger.Printf("共记录 %d 个回合的出生点", len(allRoundsSpawns))
	}
	if len(recErrors) > 0 {
		return errors.Join(recErrors...)
	}
	if err := validateModeOutput(stage, opts.Mode); err != nil {
		return fmt.Errorf("incomplete %s output: %w", opts.Mode, err)
	}
	if err := commitModeOutput(stage, finalDir); err != nil {
		return fmt.Errorf("publish %s output: %w", opts.Mode, err)
	}
	ilog.InfoLogger.Printf("模式 %s 已完成: %s", opts.Mode, finalDir)
	return nil
}

func saveFreezeTimeInfo() {
	if recordMode == "late_start" {
		ilog.InfoLogger.Println("\nlate_start 模式: 跳过冻结时间信息保存")
		return
	}

	mostCommonFreeze := getMostCommonFreezeDuration()

	for i, info := range allRoundsFreezeInfo {
		if len(info) >= 9 && info[:9] == "HALFTIME:" {
			var roundNum int
			fmt.Sscanf(info, "HALFTIME:%d", &roundNum)
			allRoundsFreezeInfo[i] = fmt.Sprintf("round%d: %.2f秒", roundNum, mostCommonFreeze)
		}
	}

	freezeFile := filepath.Join(outputBaseDir, "freeze.txt")
	file, err := os.Create(freezeFile)
	if err != nil {
		ilog.ErrorLogger.Printf("创建 freeze.txt 失败: %s\n", err.Error())
		return
	}
	defer file.Close()

	for _, info := range allRoundsFreezeInfo {
		var roundNum int
		var duration float64
		if _, err := fmt.Sscanf(info, "回合 %d: %f秒", &roundNum, &duration); err == nil {
			file.WriteString(fmt.Sprintf("round%d: %.2f秒\n", roundNum, duration))
		} else {
			file.WriteString(info + "\n")
		}
	}

	file.WriteString(fmt.Sprintf("冻结时间:%.2f秒", mostCommonFreeze))

	ilog.InfoLogger.Printf("\n冻结时间信息已保存到: %s", freezeFile)
	ilog.InfoLogger.Printf("(半场回合使用最常见冻结时间: %.2f秒)\n", mostCommonFreeze)
}

func getMostCommonFreezeDuration() float64 {
	if len(allFreezeDurations) == 0 {
		return 15.0
	}

	countMap := make(map[int]int)
	for _, duration := range allFreezeDurations {
		rounded := int(duration*10 + 0.5)
		countMap[rounded]++
	}

	maxCount := 0
	mostCommon := 150
	for duration, count := range countMap {
		if count > maxCount {
			maxCount = count
			mostCommon = duration
		}
	}

	return float64(mostCommon) / 10.0
}

func detectC4Holder(gs *dem.GameState, roundNum int) {
	if gs == nil || roundNum <= 0 {
		return
	}

	var holder *common.Player
	bomb := (*gs).Bomb()
	if bomb != nil {
		holder = bomb.Carrier
	}

	// 少数Demo在回合刚开始时Bomb.Carrier还没同步，保留库存扫描作为后备。
	if holder == nil {
		tPlayers, _ := getTeamPlayers(*gs)
		for _, player := range tPlayers {
			if player == nil {
				continue
			}
			for _, weapon := range player.Weapons() {
				if weapon != nil && weapon.Type == common.EqBomb {
					holder = player
					break
				}
			}
			if holder != nil {
				break
			}
		}
	}

	if holder == nil {
		return
	}
	setC4Holder(roundNum, holder)
}

func setC4Holder(roundNum int, holder *common.Player) {
	if roundNum <= 0 || holder == nil {
		return
	}
	record := C4HolderInfo{RoundNum: roundNum, PlayerName: holder.Name, SteamID: holder.SteamID64}
	for i := range allC4Holders {
		if allC4Holders[i].RoundNum == roundNum {
			allC4Holders[i] = record
			return
		}
	}
	allC4Holders = append(allC4Holders, record)
}

func clearC4Holder(roundNum int) {
	if roundNum <= 0 {
		return
	}
	allC4Holders = filterC4Holders(allC4Holders, roundNum)
}

func recordC4State(gs *dem.GameState, roundNum int, capturedAt string) {
	if gs == nil || roundNum <= 0 {
		return
	}
	record := C4StateInfo{RoundNum: roundNum, State: "unknown", CapturedAt: capturedAt}
	bomb := (*gs).Bomb()
	if bomb != nil {
		pos := bomb.Position()
		record.Position = fmt.Sprintf("%.1f %.1f %.1f", pos.X, pos.Y, pos.Z)
		if bomb.Carrier != nil {
			record.State = "carried"
			record.PlayerName = bomb.Carrier.Name
			record.SteamID = bomb.Carrier.SteamID64
		} else {
			record.State = "dropped"
		}
	}
	for i := range allC4States {
		if allC4States[i].RoundNum == roundNum {
			allC4States[i] = record
			return
		}
	}
	allC4States = append(allC4States, record)
}

func recordPlayerInfo(player *common.Player, roundNum int) {
	if player == nil {
		return
	}

	playerName := player.Name

	if _, exists := allPlayersInfo[playerName]; exists {
		return
	}

	crosshairCode := player.CrosshairCode()
	if crosshairCode == "" {
		crosshairCode = "N/A"
	}

	allPlayersInfo[playerName] = &PlayerInfo{
		SteamID:       player.SteamID64,
		CrosshairCode: crosshairCode,
	}
	playerInfoFirstRound[playerName] = roundNum

	ilog.InfoLogger.Printf("  [玩家信息] %s - SteamID: %d, 准星: %s",
		playerName, player.SteamID64, crosshairCode)
}

func saveC4HolderData() error {
	c4File := filepath.Join(outputBaseDir, "c4_holders.json")

	data, err := json.MarshalIndent(allC4Holders, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(c4File, data, 0644)
}

func saveC4StateData() error {
	stateFile := filepath.Join(outputBaseDir, "c4_states.json")
	data, err := json.MarshalIndent(allC4States, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile, data, 0644)
}

func saveBombPlantData() error {
	plantFile := filepath.Join(outputBaseDir, "bomb_plants.json")

	data, err := json.MarshalIndent(allBombPlants, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(plantFile, data, 0644)
}

func savePlayersInfo() error {
	playersFile := filepath.Join(outputBaseDir, "players_info.json")

	data, err := json.MarshalIndent(allPlayersInfo, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(playersFile, data, 0644)
}

func saveChatData() error {
	chatFile := filepath.Join(outputBaseDir, "chat.json")

	data, err := json.MarshalIndent(allChatMessages, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(chatFile, data, 0644)
}

func saveSpawnData() error {
	spawnFile := filepath.Join(outputBaseDir, "spawns.json")

	tSpawns := make(map[string]bool)
	ctSpawns := make(map[string]bool)

	for _, roundData := range allRoundsSpawns {
		for _, spawn := range roundData.Spawns {
			if spawn.Team == "T" {
				tSpawns[spawn.Position] = true
			} else if spawn.Team == "CT" {
				ctSpawns[spawn.Position] = true
			}
		}
	}

	tList := make([]string, 0, len(tSpawns))
	for pos := range tSpawns {
		tList = append(tList, pos)
	}
	sort.Strings(tList)

	ctList := make([]string, 0, len(ctSpawns))
	for pos := range ctSpawns {
		ctList = append(ctList, pos)
	}
	sort.Strings(ctList)

	output := map[string]interface{}{
		"rounds": allRoundsSpawns,
		"summary": map[string]interface{}{
			"T": map[string]interface{}{
				"count":     len(tList),
				"positions": tList,
			},
			"CT": map[string]interface{}{
				"count":     len(ctList),
				"positions": ctList,
			},
		},
	}

	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}

	return os.WriteFile(spawnFile, data, 0644)
}

func recordPlayersGrenades(gs *dem.GameState, roundPurchases *RoundPurchaseData) {
	allPlayers := getAllPlayers(*gs)

	for _, player := range allPlayers {
		if player == nil {
			continue
		}

		var teamMap map[string]*PlayerPurchaseData
		if player.Team == common.TeamTerrorists {
			teamMap = roundPurchases.T
		} else if player.Team == common.TeamCounterTerrorists {
			teamMap = roundPurchases.CT
		} else {
			continue
		}

		playerName := player.Name

		if _, exists := teamMap[playerName]; !exists {
			teamMap[playerName] = &PlayerPurchaseData{
				InitialInventory:      []string{},
				Purchases:             []PurchaseRecord{},
				FreezetimeEndGrenades: []string{},
			}
		}

		grenades := []string{}
		for _, weapon := range player.Weapons() {
			if weapon != nil {
				weaponName := getEquipmentName(weapon)
				if isGrenadeType(weapon.Type) {
					grenades = append(grenades, weaponName)
				}
			}
		}

		teamMap[playerName].FreezetimeEndGrenades = grenades
	}
}

func recordPlayerSpawns(gs *dem.GameState, roundNum int) {
	allPlayers := getAllPlayers(*gs)

	spawns := make([]SpawnPosition, 0, len(allPlayers))

	for _, player := range allPlayers {
		if player == nil || !player.IsAlive() {
			continue
		}

		pos := player.Position()
		teamName := ""
		switch player.Team {
		case common.TeamTerrorists:
			teamName = "T"
		case common.TeamCounterTerrorists:
			teamName = "CT"
		default:
			continue
		}

		spawn := SpawnPosition{
			PlayerName: player.Name,
			Team:       teamName,
			Position:   fmt.Sprintf("%.1f %.1f %.1f", pos.X, pos.Y, pos.Z),
		}

		spawns = append(spawns, spawn)
	}

	roundSpawn := RoundSpawnData{
		Round:  roundNum,
		Spawns: spawns,
	}

	for i := range allRoundsSpawns {
		if allRoundsSpawns[i].Round == roundNum {
			allRoundsSpawns[i] = roundSpawn
			ilog.InfoLogger.Printf("  刷新了 %d 个玩家的出生位置", len(spawns))
			return
		}
	}
	allRoundsSpawns = append(allRoundsSpawns, roundSpawn)

	ilog.InfoLogger.Printf("  记录了 %d 个玩家的出生位置", len(spawns))
}

func getWeaponSlot(eqType common.EquipmentType) int {
	switch eqType {
	case common.EqMP7, common.EqMP9, common.EqMP5, common.EqUMP,
		common.EqP90, common.EqBizon, common.EqMac10,
		common.EqAK47, common.EqM4A4, common.EqM4A1, common.EqGalil,
		common.EqFamas, common.EqAUG, common.EqSG556,
		common.EqAWP, common.EqScout, common.EqScar20, common.EqG3SG1,
		common.EqXM1014, common.EqMag7, common.EqSawedOff, common.EqNova,
		common.EqM249, common.EqNegev:
		return 0

	case common.EqP2000, common.EqGlock, common.EqP250, common.EqDeagle,
		common.EqFiveSeven, common.EqTec9, common.EqCZ, common.EqUSP,
		common.EqRevolver, common.EqDualBerettas:
		return 1

	case common.EqKnife:
		return 2

	case common.EqFlash, common.EqSmoke, common.EqHE,
		common.EqMolotov, common.EqIncendiary, common.EqDecoy:
		return 3

	case common.EqBomb:
		return 4

	case common.EqZeus, common.EqDefuseKit:
		return 5

	default:
		return -1
	}
}

func encodeDropButton(slot int) int32 {
	var slotEncoded int32
	if slot >= 0 {
		slotEncoded = int32(slot + 1)
	} else {
		slotEncoded = 0
	}

	return int32(uint32(IN_DROP) | (uint32(slotEncoded) << 27))
}
