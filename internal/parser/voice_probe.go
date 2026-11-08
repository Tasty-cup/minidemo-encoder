package parser

import (
	"fmt"
	"os"
	"strings"
)

// VoiceProbeResult reports observed encoded voice packets. It does not claim
// the recording can be decoded, or that any speech was recognized.
type VoiceProbeResult struct {
	PacketCount  int     `json:"packet_count"`
	EncodedBytes int     `json:"encoded_bytes"`
	Map          string  `json:"map"`
	Duration     float64 `json:"duration_seconds"`
}

// ProbeDemoVoice is independent of replay generation and never writes files.
// An absent packet is distinct from an unsupported/corrupt demo (error).
func ProbeDemoVoice(demoPath string) (VoiceProbeResult, error) {
	f, err := os.Open(demoPath)
	if err != nil {
		return VoiceProbeResult{}, err
	}
	var magic [8]byte
	n, readErr := f.Read(magic[:])
	f.Close()
	if readErr != nil || n != len(magic) || strings.TrimRight(string(magic[:]), "\x00") != "HL2DEMO" {
		return VoiceProbeResult{}, fmt.Errorf("not a supported CS:GO HL2DEMO file: %s", demoPath)
	}
	m, _, err := scanVoicePackets(demoPath)
	if err != nil {
		return VoiceProbeResult{}, err
	}
	return VoiceProbeResult{
		PacketCount: m.PacketCount, EncodedBytes: m.EncodedBytes,
		Map: m.Map, Duration: m.DemoSeconds,
	}, nil
}
