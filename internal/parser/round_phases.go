package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

// PhaseEvent records one observed period/round. A scoreboard-only heuristic
// cannot distinguish a knife round from a restarted pistol round; combat
// evidence is deliberately retained rather than fabricating certainty.
type PhaseEvent struct {
	Kind          string `json:"kind"`
	Round         int    `json:"round,omitempty"`
	StartTick     int    `json:"start_tick"`
	EndTick       int    `json:"end_tick,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Confidence    string `json:"confidence"`
	KnifeKills    int    `json:"knife_kills,omitempty"`
	KnifeHits     int    `json:"knife_hits,omitempty"`
	NonKnifeKills int    `json:"non_knife_kills,omitempty"`
	GunShots      int    `json:"gun_shots,omitempty"`
	Purchases     int    `json:"purchases,omitempty"`
}

type PhaseManifest struct {
	SchemaVersion   int          `json:"schema_version"`
	Mode            PlaybackMode `json:"mode"`
	Map             string       `json:"map"`
	Demo            string       `json:"demo"`
	MatchStartTicks []int        `json:"match_start_ticks"`
	Periods         []PhaseEvent `json:"periods"`
}

type phaseTracker struct {
	manifest    PhaseManifest
	activeIndex int
	warmupIndex int
	wasWarmup   bool
}

func newPhaseTracker(mode PlaybackMode, mapName, demoName string) *phaseTracker {
	return &phaseTracker{
		manifest: PhaseManifest{
			SchemaVersion: 1, Mode: mode, Map: mapName, Demo: demoName,
			MatchStartTicks: []int{}, Periods: []PhaseEvent{},
		},
		activeIndex: -1, warmupIndex: -1,
	}
}

func (p *phaseTracker) observeWarmup(warmup bool, tick int) {
	if warmup && !p.wasWarmup {
		p.manifest.Periods = append(p.manifest.Periods, PhaseEvent{
			Kind: "warmup", StartTick: tick, Confidence: "high",
			Reason: "GameRulesProxy warmup flag",
		})
		p.warmupIndex = len(p.manifest.Periods) - 1
	}
	if !warmup && p.wasWarmup && p.warmupIndex >= 0 {
		p.manifest.Periods[p.warmupIndex].EndTick = tick
		p.warmupIndex = -1
	}
	p.wasWarmup = warmup
}

func (p *phaseTracker) matchStart(tick int) {
	if len(p.manifest.MatchStartTicks) == 0 || p.manifest.MatchStartTicks[len(p.manifest.MatchStartTicks)-1] != tick {
		p.manifest.MatchStartTicks = append(p.manifest.MatchStartTicks, tick)
	}
}

func (p *phaseTracker) begin(round, tick int) {
	p.manifest.Periods = append(p.manifest.Periods, PhaseEvent{
		Kind: "candidate", Round: round, StartTick: tick, Confidence: "low",
	})
	p.activeIndex = len(p.manifest.Periods) - 1
}

func (p *phaseTracker) end(tick int) {
	if p.activeIndex >= 0 && p.activeIndex < len(p.manifest.Periods) {
		if p.manifest.Periods[p.activeIndex].EndTick == 0 {
			p.manifest.Periods[p.activeIndex].EndTick = tick
		}
	}
}

func (p *phaseTracker) kill(weapon common.EquipmentType) {
	if p.activeIndex < 0 {
		return
	}
	record := &p.manifest.Periods[p.activeIndex]
	if weapon == common.EqKnife {
		record.KnifeKills++
	} else if weapon != common.EqWorld && weapon != common.EqUnknown {
		record.NonKnifeKills++
	}
}

func (p *phaseTracker) hurt(weapon common.EquipmentType) {
	if p.activeIndex >= 0 && weapon == common.EqKnife {
		p.manifest.Periods[p.activeIndex].KnifeHits++
	}
}

func (p *phaseTracker) fire(weapon common.EquipmentType) {
	if p.activeIndex >= 0 && weapon != common.EqKnife && weapon != common.EqWorld && weapon != common.EqUnknown {
		p.manifest.Periods[p.activeIndex].GunShots++
	}
}

func (p *phaseTracker) purchase() {
	if p.activeIndex >= 0 {
		p.manifest.Periods[p.activeIndex].Purchases++
	}
}

func likelyKnife(record *PhaseEvent) bool {
	return (record.KnifeHits > 0 || record.KnifeKills > 0) &&
		record.NonKnifeKills == 0 && record.GunShots == 0 && record.Purchases == 0
}

func (p *phaseTracker) confirm(round int) {
	for i := len(p.manifest.Periods) - 1; i >= 0; i-- {
		record := &p.manifest.Periods[i]
		if record.Round == round && record.Kind == "candidate" {
			record.Kind = "official"
			record.Confidence = "high"
			record.Reason = "scoreboard advanced at next round boundary"
			return
		}
	}
}

func (p *phaseTracker) discard(round int, reason string) {
	for i := len(p.manifest.Periods) - 1; i >= 0; i-- {
		record := &p.manifest.Periods[i]
		if record.Round != round || record.Kind != "candidate" {
			continue
		}
		if likelyKnife(record) {
			record.Kind = "knife"
			record.Confidence = "medium"
			record.Reason = "unscored pre-match round with knife-only combat; " + reason
		} else {
			record.Kind = "unscored"
			record.Confidence = "high"
			record.Reason = reason
		}
		return
	}
}

// Every previous score in the old session becomes unofficial when the
// scoreboard resets, including already-confirmed knife rounds.
func (p *phaseTracker) resetSession(reason string) {
	for i := range p.manifest.Periods {
		record := &p.manifest.Periods[i]
		if record.Kind != "candidate" && record.Kind != "official" {
			continue
		}
		if likelyKnife(record) {
			record.Kind = "knife"
			record.Confidence = "high"
			record.Reason = "scoreboard reset after knife-only round; " + reason
		} else {
			record.Kind = "restarted"
			record.Confidence = "high"
			record.Reason = reason
		}
	}
	p.activeIndex = -1
}

func (p *phaseTracker) finish(lastTick int) {
	p.observeWarmup(false, lastTick)
	p.end(lastTick)
}

func (p *phaseTracker) save(dir string) error {
	data, err := json.MarshalIndent(p.manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "rounds.json"), data, 0644); err != nil {
		return fmt.Errorf("write round classification: %w", err)
	}
	return nil
}
