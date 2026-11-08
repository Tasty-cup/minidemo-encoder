package parser

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

func TestFullRECHeaderUsesActualFirstFrame(t *testing.T) {
	encoder.Reset()
	defer encoder.Reset()
	output := t.TempDir()
	encoder.SetSaveDir(output)
	const name = "Pilot"
	encoder.InitPlayer(encoder.FrameInitInfo{
		PlayerName: name, Position: [3]float32{999, 999, 999}, Angles: [2]float32{80, 170},
	})
	encoder.PlayerFramesMap[name] = []encoder.FrameInfo{
		{SourceTick: 100, SourcePosition: 100, Origin: [3]float32{4, 5, 6}, PredictedAngles: [2]float32{10, 20}},
		{SourceTick: 101, SourcePosition: 101, Origin: [3]float32{4.5, 5, 6}, PredictedAngles: [2]float32{11, 21}},
	}
	if !synchronizeRECHeader(name) {
		t.Fatal("expected a header update from a valid first frame")
	}
	if err := encoder.WriteToRecFile(name, 1, "T"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(output, "round1", "T", name+".rec"))
	if err != nil {
		t.Fatal(err)
	}
	posOffset := 10 + len(name)
	value := func(index int) float32 {
		return math.Float32frombits(binary.LittleEndian.Uint32(raw[posOffset+index*4:]))
	}
	for index, want := range []float32{4, 5, 6, 10, 20} {
		if got := value(index); got != want {
			t.Fatalf("initial header field[%d] = %v, want %v", index, got, want)
		}
	}
}
