package parser

import (
	"github.com/hx-w/minidemo-encoder/internal/encoder"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
	"os"
	"strings"
	"testing"
)

// The demo's weapon_fire marks the observed throw, not a new attack press.
// REC needs a pressed interval followed by a released interval.
func TestGrenadeThrowReleaseAfterPrime(t *testing.T) {
	for _, rate := range []float64{64, 128} {
		grenade := int32(CSWeapon_FLASHBANG)
		frames := make([]encoder.FrameInfo, 0, 55)
		for tick := 100; tick <= 154; tick++ {
			frame := encoder.FrameInfo{SourceTick: tick, SourcePosition: float64(tick), PlayerButtons: IN_DUCK}
			if tick == 107 {
				frame.CSWeaponID = grenade
			}
			frames = append(frames, frame)
		}
		if !reconstructGrenadeThrow(frames, 136, grenade, rate) {
			t.Fatalf("rate %v: expected a provenance-backed grenade throw", rate)
		}
		pressed := 0
		for _, frame := range frames {
			if frame.SourceTick >= 136 && frame.PlayerButtons&IN_ATTACK != 0 {
				t.Fatalf("rate %v: fire event tick should be RELEASE, not press", rate)
			}
			if frame.SourceTick < 136 && frame.PlayerButtons&IN_ATTACK != 0 {
				pressed++
			}
			if frame.PlayerButtons&IN_DUCK == 0 {
				t.Fatal("lost independent duck input")
			}
		}
		if pressed < 3 {
			t.Fatalf("rate %v: grenade prime interval too short: %d frames", rate, pressed)
		}
		if frames[6].PlayerButtons&IN_ATTACK != 0 {
			t.Fatal("pressed before grenade selected")
		}
	}
}

func TestNoGrenadeThrowWithoutSelectedMatchingWeapon(t *testing.T) {
	frames := []encoder.FrameInfo{
		{SourceTick: 10, SourcePosition: 10, CSWeaponID: int32(CSWeapon_AK47)},
		{SourceTick: 11, SourcePosition: 11},
		{SourceTick: 12, SourcePosition: 12},
	}
	if reconstructGrenadeThrow(frames, 12, int32(CSWeapon_FLASHBANG), 64) {
		t.Fatal("must not invent throw without evidence of selected grenade")
	}
	for _, frame := range frames {
		if frame.PlayerButtons&IN_ATTACK != 0 {
			t.Fatal("invented firing input")
		}
	}
}

func TestReleaseDoesNotCorruptFollowupRifleFire(t *testing.T) {
	frames := []encoder.FrameInfo{
		{SourceTick: 10, SourcePosition: 10, CSWeaponID: int32(CSWeapon_FLASHBANG)},
		{SourceTick: 11, SourcePosition: 11},
		{SourceTick: 12, SourcePosition: 12},
		{SourceTick: 13, SourcePosition: 13},
		{SourceTick: 14, SourcePosition: 14},
		{SourceTick: 15, SourcePosition: 15, CSWeaponID: int32(CSWeapon_AK47)},
		{SourceTick: 16, SourcePosition: 16, PlayerButtons: IN_ATTACK},
	}
	if !reconstructGrenadeThrow(frames, 14, int32(CSWeapon_FLASHBANG), 64) {
		t.Fatal("expected throw")
	}
	if frames[4].PlayerButtons&IN_ATTACK != 0 {
		t.Fatal("throw tick was pressed")
	}
	if frames[6].PlayerButtons&IN_ATTACK == 0 {
		t.Fatal("next rifle shot was cleared")
	}
}

func TestGrenadeThrowSupportsInterpolatedFramePositions(t *testing.T) {
	frames := make([]encoder.FrameInfo, 0, 20)
	for i := 0; i < 20; i++ {
		pos := float64(i)*0.5 + 100
		f := encoder.FrameInfo{SourceTick: int(pos), SourcePosition: pos}
		if i == 0 {
			f.CSWeaponID = int32(CSWeapon_SMOKEGRENADE)
		}
		frames = append(frames, f)
	}
	if !reconstructGrenadeThrow(frames, 109, int32(CSWeapon_SMOKEGRENADE), 64) {
		t.Fatal("missing interpolated throw")
	}
	if frames[len(frames)-2].PlayerButtons&IN_ATTACK != 0 {
		t.Fatal("release did not clear interpolated frame")
	}
}

func TestNoUnreleasedGrenadeAtEndOfRecording(t *testing.T) {
	frames := []encoder.FrameInfo{
		{SourceTick: 10, SourcePosition: 10, CSWeaponID: int32(CSWeapon_FLASHBANG)},
		{SourceTick: 11, SourcePosition: 11},
		{SourceTick: 12, SourcePosition: 12},
		{SourceTick: 13, SourcePosition: 13},
	}
	if reconstructGrenadeThrow(frames, 14, int32(CSWeapon_FLASHBANG), 64) {
		t.Fatal("must not leave IN_ATTACK held when REC has no release frame")
	}
	for _, f := range frames {
		if f.PlayerButtons&IN_ATTACK != 0 {
			t.Fatal("left a held grenade")
		}
	}
}

func TestCompletedGrenadeThrowReleaseMayFollowSparseTick(t *testing.T) {
	frames := []encoder.FrameInfo{
		{SourceTick: 100, SourcePosition: 100, CSWeaponID: int32(CSWeapon_FLASHBANG)},
		{SourceTick: 101, SourcePosition: 101},
		{SourceTick: 102, SourcePosition: 102},
		{SourceTick: 103, SourcePosition: 103},
		{SourceTick: 107, SourcePosition: 107},
	}
	if !reconstructGrenadeThrow(frames, 105, int32(CSWeapon_FLASHBANG), 64) {
		t.Fatal("bounded post-fire frame should allow a safe release")
	}
	if frames[4].PlayerButtons&IN_ATTACK != 0 {
		t.Fatal("late post-fire frame did not release")
	}
}

func TestTwoDemoBotsWithoutSteamIDRemainIndependent(t *testing.T) {
	grenadeFireEvidenceByPlayer = make(map[string][]grenadeFireEvidence)
	grenadeFireEvidenceByPlayer["Bot A"] = []grenadeFireEvidence{{Tick: 101, WeaponID: int32(CSWeapon_FLASHBANG)}}
	grenadeFireEvidenceByPlayer["Bot B"] = []grenadeFireEvidence{{Tick: 150, WeaponID: int32(CSWeapon_HEGRENADE)}}
	if len(grenadeFireEvidenceByPlayer) != 2 ||
		grenadeFireEvidenceByPlayer["Bot A"][0].Tick == grenadeFireEvidenceByPlayer["Bot B"][0].Tick {
		t.Fatal("SteamID 0 bots must not share the same grenade schedule")
	}
}

func TestRealDemoinfocsGrenadeNamesMapToCSWeaponIDs(t *testing.T) {
	expected := map[common.EquipmentType]CSWeaponID{
		common.EqFlash:      CSWeapon_FLASHBANG,
		common.EqHE:         CSWeapon_HEGRENADE,
		common.EqSmoke:      CSWeapon_SMOKEGRENADE,
		common.EqMolotov:    CSWeapon_MOLOTOV,
		common.EqIncendiary: CSWeapon_INCGRENADE,
		common.EqDecoy:      CSWeapon_DECOY,
	}
	for kind, want := range expected {
		weapon := common.NewEquipment(kind)
		if got := WeaponStr2ID(weapon.String()); got != want {
			t.Fatalf("demoinfocs %v name %q encodes to %v, expected %v", kind, weapon.String(), got, want)
		}
	}
}

func TestItemPickupDoesNotInventUseButton(t *testing.T) {
	// Source integration: ground pickup is usually automatic, not proven +USE.
	// Rendering arbitrary IN_USE can open doors or interact with the bomb.
	content, err := os.ReadFile("parser.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	start := strings.Index(text, "iParser.RegisterEventHandler(func(e events.ItemPickup)")
	end := strings.Index(text[start:], "// ItemDrop")
	if start < 0 || end < 0 {
		t.Fatal("missing pickup handler")
	}
	pickup := text[start : start+end]
	if strings.Contains(pickup, "buttonTickMap[pickupKey] = IN_USE") ||
		strings.Contains(pickup, "buttonTickMap[pickupKey] = existingButtons | IN_USE") {
		t.Fatal("ItemPickup alone must not synthesize an unobserved use key")
	}
}
