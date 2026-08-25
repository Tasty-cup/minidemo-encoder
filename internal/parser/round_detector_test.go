package parser

import "testing"

func TestRoundDetectorConfirmsPreviousRoundFromNextScore(t *testing.T) {
	d := newRoundDetector()

	first := d.onRoundBoundary(0, 100)
	if !first.Accept || first.LogicalRound != 1 {
		t.Fatalf("first candidate: %+v", first)
	}
	d.onRoundEnd()

	second := d.onRoundBoundary(1, 1000)
	if second.ConfirmRound != 1 || !second.Accept || second.LogicalRound != 2 {
		t.Fatalf("second boundary: %+v", second)
	}
}

func TestRoundDetectorRepeatedZeroScoreKeepsLookingForRoundOne(t *testing.T) {
	d := newRoundDetector()

	d.onRoundBoundary(0, 100)
	d.onRoundEnd()
	second := d.onRoundBoundary(0, 1000)
	if second.DiscardRound != 1 || second.LogicalRound != 1 {
		t.Fatalf("expected restarted round1 candidate, got %+v", second)
	}

	d.onRoundEnd()
	third := d.onRoundBoundary(0, 2000)
	if third.DiscardRound != 1 || third.LogicalRound != 1 {
		t.Fatalf("expected another round1 candidate, got %+v", third)
	}
}

func TestRoundDetectorKnifeRoundIsRolledBackAfterRestart(t *testing.T) {
	d := newRoundDetector()

	d.onRoundBoundary(0, 100)
	d.onRoundEnd()
	knifeSecond := d.onRoundBoundary(1, 1000)
	if knifeSecond.ConfirmRound != 1 || knifeSecond.LogicalRound != 2 {
		t.Fatalf("knife confirmation: %+v", knifeSecond)
	}

	// The server restarts before the real pistol round and the scoreboard
	// returns to 0:0. Everything recorded before this point must be reset.
	pistol := d.onRoundBoundary(0, 2000)
	if !pistol.ResetMatch || !pistol.Accept || pistol.LogicalRound != 1 {
		t.Fatalf("restart pistol: %+v", pistol)
	}
}

func TestRoundDetectorIgnoresDuplicateBoundary(t *testing.T) {
	d := newRoundDetector()

	first := d.onRoundBoundary(0, 100)
	if !first.Accept {
		t.Fatalf("first candidate rejected: %+v", first)
	}

	duplicate := d.onRoundBoundary(0, 104)
	if duplicate.Accept || duplicate.DiscardRound != 0 || duplicate.ConfirmRound != 0 {
		t.Fatalf("duplicate boundary changed state: %+v", duplicate)
	}
}

func TestRoundDetectorStartsMidMatchFromScore(t *testing.T) {
	d := newRoundDetector()

	decision := d.onRoundBoundary(3, 100)
	if !decision.Accept || decision.LogicalRound != 4 {
		t.Fatalf("expected round4 candidate, got %+v", decision)
	}
}

func TestRoundDetectorFinalizesLastRoundFromFinalScore(t *testing.T) {
	d := newRoundDetector()

	d.onRoundBoundary(0, 100)
	d.onRoundEnd()
	decision := d.finalize(1)
	if decision.ConfirmRound != 1 {
		t.Fatalf("expected final round1 confirmation, got %+v", decision)
	}
}
