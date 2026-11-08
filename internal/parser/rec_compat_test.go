package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

// Linux SourceMod paths are case-sensitive. bot_replay.sp expects T and CT.
func TestRecTeamFoldersMatchBotReplay(t *testing.T) {
	root := t.TempDir()
	encoder.Reset()
	encoder.SetSaveDir(root)
	defer func() {
		encoder.Reset()
		encoder.SetSaveDir("output")
	}()

	for _, item := range []struct {
		team   common.Team
		folder string
		name   string
	}{
		{common.TeamTerrorists, "T", "T-Review"},
		{common.TeamCounterTerrorists, "CT", "CT-Review"},
	} {
		player := &common.Player{Name: item.name, Team: item.team}
		encoder.InitPlayer(encoder.FrameInitInfo{PlayerName: item.name})
		encoder.PlayerFramesMap[item.name] = []encoder.FrameInfo{{SourceTick: 1}}
		if err := saveToRecFile(player, 1); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "round1", item.folder, item.name+".rec")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing expected replay file %s: %v", path, err)
		}
	}
}
