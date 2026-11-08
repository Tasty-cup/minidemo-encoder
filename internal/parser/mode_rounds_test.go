package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

func TestPlaybackModeOutputSeparateAndPreserveOldOnFailure(t *testing.T) {
	root := t.TempDir()
	pre, preDest, err := stageModeOutput(root, ModePreGame, "de_mirage", "match")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pre, "purchases.json"), []byte("pregame"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := commitModeOutput(pre, preDest); err != nil {
		t.Fatal(err)
	}
	full, fullDest, err := stageModeOutput(root, ModeFull, "de_mirage", "match")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "purchases.json"), []byte("full"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := commitModeOutput(full, fullDest); err != nil {
		t.Fatal(err)
	}
	p, err := os.ReadFile(filepath.Join(preDest, "purchases.json"))
	if err != nil || string(p) != "pregame" {
		t.Fatalf("pregame overwritten: %s %v", p, err)
	}
	f, err := os.ReadFile(filepath.Join(fullDest, "purchases.json"))
	if err != nil || string(f) != "full" {
		t.Fatalf("full overwritten: %s %v", f, err)
	}
	pending, _, err := stageModeOutput(root, ModeFull, "de_mirage", "match")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(pending)
	old, err := os.ReadFile(filepath.Join(fullDest, "purchases.json"))
	if err != nil || string(old) != "full" {
		t.Fatalf("pending output modified successful output: %q %v", old, err)
	}
}

func TestWarmupKnifeAndRestartClassification(t *testing.T) {
	phase := newPhaseTracker(ModeFull, "de_mirage", "demo")
	phase.observeWarmup(true, 1)
	phase.observeWarmup(false, 100)
	phase.begin(1, 110)
	phase.hurt(common.EqKnife)
	phase.kill(common.EqKnife)
	phase.end(300)
	phase.confirm(1)
	phase.resetSession("scoreboard moved backwards")
	phase.begin(1, 500)
	phase.fire(common.EqAK47)
	phase.end(700)
	phase.confirm(1)
	if len(phase.manifest.Periods) != 3 {
		t.Fatalf("unexpected periods: %+v", phase.manifest.Periods)
	}
	if phase.manifest.Periods[0].Kind != "warmup" || phase.manifest.Periods[0].EndTick != 100 {
		t.Fatalf("warmup: %+v", phase.manifest.Periods[0])
	}
	if phase.manifest.Periods[1].Kind != "knife" || phase.manifest.Periods[1].Confidence != "high" {
		t.Fatalf("knife classification: %+v", phase.manifest.Periods[1])
	}
	if phase.manifest.Periods[2].Kind != "official" {
		t.Fatalf("official classification: %+v", phase.manifest.Periods[2])
	}
}

func TestUnscoredRoundDoesNotAutomaticallyBecomeKnife(t *testing.T) {
	phase := newPhaseTracker(ModeFull, "de_mirage", "demo")
	phase.begin(1, 100)
	phase.fire(common.EqAK47)
	phase.hurt(common.EqKnife)
	phase.discard(1, "score unchanged")
	if got := phase.manifest.Periods[0].Kind; got != "unscored" {
		t.Fatalf("mixed combat should not be called knife: %s", got)
	}
}

func TestInterpolateSixtyFourTickDemoValidatesAt128FPS(t *testing.T) {
	const name = "review-64tick"
	encoder.PlayerFramesMap[name] = []encoder.FrameInfo{
		{SourceTick: 100, SourcePosition: 100},
		{SourceTick: 101, SourcePosition: 101},
	}
	defer delete(encoder.PlayerFramesMap, name)
	buttonTickMap = make(map[TickPlayer]int32)
	interpolateFrames(name, 77, 128, 64)
	frames := encoder.PlayerFramesMap[name]
	if len(frames) != 3 {
		t.Fatalf("expected 3 frames, got %d", len(frames))
	}
	if frames[1].SourcePosition != 100.5 {
		t.Fatalf("fractional position: %f", frames[1].SourcePosition)
	}
	if err := encoder.ValidateFrames(name, frames); err != nil {
		t.Fatal(err)
	}
}
