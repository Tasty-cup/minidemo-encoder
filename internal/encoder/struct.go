package encoder

type FrameInitInfo struct {
	PlayerName string
	Position   [3]float32
	Angles     [2]float32
}

// replay frame
type FrameInfo struct {
	SourceTick int
	// Fractional demo tick of an output frame. Zero falls back to SourceTick.
	// This permits output rates higher than the source tick rate.
	SourcePosition    float64
	PersistentButtons int32
	MoveCropScale     float32
	IsAirborne        bool
	OnLadder          bool
	PlayerButtons     int32
	PlayerImpulse     int32
	ActualVelocity    [3]float32
	PredictedVelocity [3]float32
	PredictedAngles   [2]float32
	Origin            [3]float32
	CSWeaponID        int32
	PlayerSubtype     int32
	PlayerSeed        int32
	AdditionalFields  int32
	// 附加信息
	AtOrigin   [3]float32
	AtAngles   [3]float32
	AtVelocity [3]float32
}
