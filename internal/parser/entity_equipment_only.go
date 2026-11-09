package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	dem "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/events"
)

// AnalyzeEntityEquipmentOnly reuses the already classified rounds, parses
// equipment entity events and writes ONLY to output/entity-audit. It never
// regenerates or rewrites any existing REC, purchases, voice, or live game files.
// The output is evidence for a future causal replay engine, not a live action.
func AnalyzeEntityEquipmentOnly(demoPath, outputRoot string, mode PlaybackMode) (EntityEquipmentEvidence, error) {
	if mode != ModeFull && mode != ModePreGame {
		return EntityEquipmentEvidence{}, fmt.Errorf("equipment audit needs full or pregame rounds, got %q", mode)
	}
	mapName, demoName, err := ReplayOutputIdentity(demoPath)
	if err != nil {
		return EntityEquipmentEvidence{}, err
	}
	roundJSON := filepath.Join(outputRoot, string(mode), mapName, demoName, "rounds.json")
	raw, err := os.ReadFile(roundJSON)
	if err != nil {
		return EntityEquipmentEvidence{}, fmt.Errorf("existing round classification required: %w", err)
	}
	var periods PhaseManifest
	if err := json.Unmarshal(raw, &periods); err != nil {
		return EntityEquipmentEvidence{}, fmt.Errorf("round classification is invalid: %w", err)
	}
	if periods.Map != mapName || periods.Demo != demoName || periods.Mode != mode || len(periods.Periods) == 0 {
		return EntityEquipmentEvidence{}, fmt.Errorf("round classification does not match this recording and mode")
	}
	f, err := os.Open(demoPath)
	if err != nil {
		return EntityEquipmentEvidence{}, err
	}
	defer f.Close()
	p := dem.NewParser(f)
	defer p.Close()
	header, err := p.ParseHeader()
	if err != nil {
		return EntityEquipmentEvidence{}, err
	}
	if safePathComponent(header.MapName) != mapName {
		return EntityEquipmentEvidence{}, fmt.Errorf("recording map changed since its rounds.json was parsed")
	}
	audit := newEntityEquipmentAudit()

	p.RegisterEventHandler(func(e events.ItemDrop) {
		if e.Player == nil || e.Weapon == nil {
			return
		}
		tick := p.GameState().IngameTick()
		_, round, _, kind := voicePeriodAtTick(periods.Periods, tick)
		if kind != "official" || round <= 0 {
			return
		}
		audit.observe(round, tick, "item_drop", e.Player, e.Weapon)
	})
	p.RegisterEventHandler(func(e events.ItemPickup) {
		if e.Player == nil || e.Weapon == nil {
			return
		}
		tick := p.GameState().IngameTick()
		_, round, _, kind := voicePeriodAtTick(periods.Periods, tick)
		if kind != "official" || round <= 0 {
			return
		}
		audit.observe(round, tick, "item_pickup", e.Player, e.Weapon)
	})
	if err := p.ParseToEnd(); err != nil {
		return EntityEquipmentEvidence{}, fmt.Errorf("scan same-entity weapon observations: %w", err)
	}
	// Publish atomically under a distinct root. No existing full/pregame REC
	// path is ever opened for writing.
	// Full and pregame are separate classifications. Never let auditing one
	// silently overwrite the other's previously verified transfer evidence.
	stage, target, err := stageModeOutput(filepath.Join(outputRoot, "entity-audit"), mode, mapName, demoName)
	if err != nil {
		return EntityEquipmentEvidence{}, err
	}
	defer os.RemoveAll(stage)
	result, err := audit.write(filepath.Join(stage, "entity_equipment_evidence.json"), mapName, demoName, string(mode))
	if err != nil {
		return EntityEquipmentEvidence{}, err
	}
	if err := commitModeOutput(stage, target); err != nil {
		return EntityEquipmentEvidence{}, err
	}
	return result, nil
}
