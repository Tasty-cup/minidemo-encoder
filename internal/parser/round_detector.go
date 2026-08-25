package parser

type roundStartDecision struct {
	Accept       bool
	LogicalRound int
	ConfirmRound int
	DiscardRound int
	ResetMatch   bool
	Reason       string
}

type roundCandidate struct {
	LogicalRound int
	ScoreStart   int
	StartTick    int
	Ended        bool
}

type roundDetector struct {
	candidate   *roundCandidate
	lastScore   int
	hasObserved bool
}

func newRoundDetector() *roundDetector {
	return &roundDetector{}
}

func (d *roundDetector) onRoundEnd() {
	if d.candidate != nil {
		d.candidate.Ended = true
	}
}

// onRoundBoundary treats the scoreboard as the source of truth.
//
// A round that starts while the total score is N is a candidate for round
// N+1. It is only confirmed when a later round boundary shows that the score
// has advanced. This intentionally ignores warmup / MatchStart /
// TotalRoundsPlayed because those values are unreliable in many community
// demos. Knife rounds or restarted pistol rounds are rolled back if the score
// later moves backwards.
func (d *roundDetector) onRoundBoundary(score, startTick int) roundStartDecision {
	decision := roundStartDecision{}

	if score < 0 {
		score = 0
	}

	if d.hasObserved && score < d.lastScore {
		decision.ResetMatch = true
		decision.Reason = "scoreboard moved backwards"
		d.resetSession()
	}

	if d.candidate != nil {
		candidate := d.candidate

		// Some demos dispatch the same RoundStart more than once. Keep the
		// current candidate if it is still active and the duplicate arrives
		// almost immediately with the same score.
		if !candidate.Ended && score == candidate.ScoreStart {
			tickDelta := startTick - candidate.StartTick
			if tickDelta < 0 {
				tickDelta = -tickDelta
			}
			if tickDelta <= 8 {
				decision.Reason = "duplicate round boundary near the same tick"
				d.observe(score)
				return decision
			}
		}

		if score > candidate.ScoreStart {
			decision.ConfirmRound = candidate.LogicalRound
		} else {
			decision.DiscardRound = candidate.LogicalRound
			if decision.Reason == "" {
				decision.Reason = "candidate round did not advance scoreboard"
			}
		}
		d.candidate = nil
	}

	logicalRound := score + 1
	d.candidate = &roundCandidate{
		LogicalRound: logicalRound,
		ScoreStart:   score,
		StartTick:    startTick,
	}

	decision.Accept = true
	decision.LogicalRound = logicalRound
	d.observe(score)
	return decision
}

func (d *roundDetector) finalize(score int) roundStartDecision {
	decision := roundStartDecision{}
	if d.candidate == nil {
		return decision
	}

	if score < 0 {
		score = 0
	}

	if d.hasObserved && score < d.lastScore {
		decision.ResetMatch = true
		decision.DiscardRound = d.candidate.LogicalRound
		decision.Reason = "scoreboard moved backwards at end of demo"
		d.resetSession()
		return decision
	}

	if score > d.candidate.ScoreStart {
		decision.ConfirmRound = d.candidate.LogicalRound
	} else {
		decision.DiscardRound = d.candidate.LogicalRound
		decision.Reason = "last candidate round was not confirmed by scoreboard"
	}

	d.candidate = nil
	d.observe(score)
	return decision
}

func (d *roundDetector) resetSession() {
	d.candidate = nil
	d.lastScore = 0
	d.hasObserved = false
}

func (d *roundDetector) observe(score int) {
	d.lastScore = score
	d.hasObserved = true
}
