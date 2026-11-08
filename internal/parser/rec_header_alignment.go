package parser

import "github.com/hx-w/minidemo-encoder/internal/encoder"

// The full-mode header was captured at RoundStart, but the first surviving
// FrameDone may arrive after spawn/teleport/equipment initialization. Both
// full and pregame REC headers must match the first *encoded* frame.
func synchronizeRECHeader(playerName string) bool {
	frames := encoder.PlayerFramesMap[playerName]
	if len(frames) == 0 {
		return false
	}
	encoder.SetInitialFrame(playerName, frames[0])
	return true
}
