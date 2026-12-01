package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	dem "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs"
	democommon "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/msg"
	"google.golang.org/protobuf/proto"
)

// Voice audio is opt-in: the independent CS:GO decoder requires native CELT
// libraries and cannot safely be linked into this platform-neutral encoder.
type VoiceMode string

const (
	VoiceOff        VoiceMode = "off"
	VoiceIndex      VoiceMode = "index"
	VoiceSplitFull  VoiceMode = "split-full"
	VoiceSingleFull VoiceMode = "single-full"
)

type VoiceCodec struct {
	Name    string `json:"name"`
	Quality int32  `json:"quality"`
	Version int32  `json:"version"`
}

type voicePacket struct {
	Tick      int
	Seconds   float64
	SteamID   uint64
	Client    int32
	Name      string
	Team      string
	LifeState string
	Bytes     int
	Period    int
	Round     int
	Kind      string
	StartTick int
}

// VoiceTurn is a *packet burst*, not a transcript or a decoded speech
// duration. Its last timestamp is the timestamp of the final observed packet.
type VoiceTurn struct {
	SteamID64              uint64  `json:"steam_id64"`
	ClientSlot             int32   `json:"client_slot"`
	PlayerName             string  `json:"player_name,omitempty"`
	Team                   string  `json:"team"`
	LifeState              string  `json:"life_state"`
	PeriodIndex            int     `json:"period_index"`
	PeriodKind             string  `json:"period_kind"`
	Round                  int     `json:"round"`
	PeriodStartTick        int     `json:"period_start_tick,omitempty"`
	FirstPacketTick        int     `json:"first_packet_tick"`
	LastPacketTick         int     `json:"last_packet_tick"`
	FirstPacketSeconds     float64 `json:"first_packet_seconds"`
	LastPacketSeconds      float64 `json:"last_packet_seconds"`
	SecondsFromPeriodStart float64 `json:"seconds_from_period_start"`
	PacketCount            int     `json:"packet_count"`
	EncodedBytes           int     `json:"encoded_bytes"`
}

type VoiceManifest struct {
	SchemaVersion  int         `json:"schema_version"`
	Demo           string      `json:"demo"`
	Map            string      `json:"map"`
	TimeBasis      string      `json:"time_basis"`
	TickRate       float64     `json:"tick_rate"`
	DemoSeconds    float64     `json:"demo_seconds"`
	Codec          *VoiceCodec `json:"codec,omitempty"`
	PacketCount    int         `json:"packet_count"`
	EncodedBytes   int         `json:"encoded_bytes"`
	Status         string      `json:"status"`
	AudioMode      VoiceMode   `json:"audio_mode"`
	AudioFiles     []string    `json:"audio_files"`
	RoundReference string      `json:"round_reference"`
	Turns          []VoiceTurn `json:"turns"`
}

func selectVoiceSpeakerPlayer(players []*democommon.Player, steamID uint64, clientSlot int32) *democommon.Player {
	if steamID == 0 {
		return nil
	}
	var best *democommon.Player
	bestScore := -1
	for _, player := range players {
		if player == nil || player.SteamID64 != steamID {
			continue
		}
		score := 0
		if player.Team == democommon.TeamTerrorists || player.Team == democommon.TeamCounterTerrorists {
			score += 8
		} else if player.Team == democommon.TeamSpectators {
			score += 2
		}
		if player.IsConnected {
			score += 4
		}
		if player.EntityID == int(clientSlot)+1 {
			score += 2
		}
		if player.Name != "" {
			score++
		}
		if best == nil || score > bestScore ||
			(score == bestScore && (player.EntityID < best.EntityID ||
				(player.EntityID == best.EntityID && player.UserID < best.UserID))) {
			best = player
			bestScore = score
		}
	}
	return best
}

func scanVoicePackets(demoPath string) (*VoiceManifest, []voicePacket, error) {
	f, err := os.Open(demoPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open demo for voice: %w", err)
	}
	defer f.Close()

	config := dem.DefaultParserConfig
	config.AdditionalNetMessageCreators = map[int]dem.NetMessageCreator{
		int(msg.SVC_Messages_svc_VoiceData): func() proto.Message { return new(msg.CSVCMsg_VoiceData) },
		int(msg.SVC_Messages_svc_VoiceInit): func() proto.Message { return new(msg.CSVCMsg_VoiceInit) },
	}
	p := dem.NewParserWithConfig(f, config)
	defer p.Close()
	header, err := p.ParseHeader()
	if err != nil {
		return nil, nil, fmt.Errorf("read voice demo header: %w", err)
	}
	m := &VoiceManifest{
		SchemaVersion: 1,
		Demo:          strings.TrimSuffix(filepath.Base(demoPath), filepath.Ext(demoPath)),
		Map:           header.MapName,
		TimeBasis:     "demo_elapsed_seconds (packets); source_demo_ticks (rounds)",
		Status:        "no_voice_packets",
		AudioMode:     VoiceIndex,
		AudioFiles:    []string{},
		Turns:         []VoiceTurn{},
	}
	packets := make([]voicePacket, 0, 2048)
	p.RegisterNetMessageHandler(func(v *msg.CSVCMsg_VoiceInit) {
		m.Codec = &VoiceCodec{Name: v.GetCodec(), Quality: v.GetQuality(), Version: v.GetVersion()}
	})
	p.RegisterNetMessageHandler(func(v *msg.CSVCMsg_VoiceData) {
		dataSize := len(v.GetVoiceData())
		if dataSize == 0 {
			return
		}
		id := v.GetXuid()
		team, life, name := "unknown", "unknown", ""
		// SteamID64 is often zero for bots. Client slot remains available
		// to distinguish zero-SteamID speakers without inventing identities.
		// Participants().All() has random map order; score candidates
		// deterministically so stale disconnected/unassigned entries never flip team.
		if player := selectVoiceSpeakerPlayer(p.GameState().Participants().All(), id, v.GetClient()); player != nil {
			name = player.Name
			if player.IsAlive() {
				life = "alive"
			} else {
				life = "dead"
			}
			switch player.Team {
			case democommon.TeamTerrorists:
				team = "T"
			case democommon.TeamCounterTerrorists:
				team = "CT"
			case democommon.TeamSpectators:
				team = "spectator"
			}
		}
		packets = append(packets, voicePacket{
			Tick: p.GameState().IngameTick(), Seconds: p.CurrentTime().Seconds(),
			SteamID: id, Client: v.GetClient(), Name: name, Team: team,
			LifeState: life, Bytes: dataSize, Period: -1,
		})
		m.PacketCount++
		m.EncodedBytes += dataSize
	})
	if err := p.ParseToEnd(); err != nil {
		return nil, nil, fmt.Errorf("scan voice network packets: %w", err)
	}
	m.DemoSeconds = p.CurrentTime().Seconds()
	m.TickRate = p.TickRate()
	if m.PacketCount > 0 {
		m.Status = "indexed"
	}
	return m, packets, nil
}

// Choose the most recent matching period when event boundaries overlap.
// EndTick is exclusive; a zero end means the demo ended before this period
// was closed. Unmatched packets remain explicitly outside a known round.
func voicePeriodAtTick(periods []PhaseEvent, tick int) (index, round, start int, kind string) {
	index, kind = -1, "outside_round"
	latestStart := -1
	for i, p := range periods {
		if tick < p.StartTick || (p.EndTick != 0 && tick >= p.EndTick) {
			continue
		}
		if p.StartTick >= latestStart {
			index, round, start, kind = i, p.Round, p.StartTick, p.Kind
			latestStart = p.StartTick
		}
	}
	return
}

func lastTeamOrEmpty(last *VoiceTurn) string {
	if last == nil {
		return ""
	}
	return last.Team
}

func joinVoicePackets(packets []voicePacket, periods []PhaseEvent, tickRate float64) []VoiceTurn {
	bySpeaker := make(map[string][]voicePacket)
	for _, packet := range packets {
		packet.Period, packet.Round, packet.StartTick, packet.Kind = voicePeriodAtTick(periods, packet.Tick)
		key := "xuid:" + strconv.FormatUint(packet.SteamID, 10)
		if packet.SteamID == 0 {
			key = "slot:" + strconv.FormatInt(int64(packet.Client), 10)
		}
		bySpeaker[key] = append(bySpeaker[key], packet)
	}
	var turns []VoiceTurn
	for _, parts := range bySpeaker {
		sort.SliceStable(parts, func(i, j int) bool {
			if parts[i].Seconds == parts[j].Seconds {
				return parts[i].Tick < parts[j].Tick
			}
			return parts[i].Seconds < parts[j].Seconds
		})
		var last *VoiceTurn
		for _, packet := range parts {
			sameTeam := packet.Team == lastTeamOrEmpty(last) ||
				packet.Team == "unknown" || lastTeamOrEmpty(last) == "unknown"
			merge := last != nil &&
				packet.Seconds >= last.LastPacketSeconds &&
				packet.Seconds-last.LastPacketSeconds <= 0.7 &&
				packet.Period == last.PeriodIndex &&
				sameTeam && packet.LifeState == last.LifeState &&
				packet.Name == last.PlayerName
			if !merge {
				turns = append(turns, VoiceTurn{
					SteamID64: packet.SteamID, ClientSlot: packet.Client,
					PlayerName: packet.Name, Team: packet.Team,
					LifeState: packet.LifeState, PeriodIndex: packet.Period,
					PeriodKind: packet.Kind, Round: packet.Round,
					PeriodStartTick: packet.StartTick,
					FirstPacketTick: packet.Tick, LastPacketTick: packet.Tick,
					FirstPacketSeconds: packet.Seconds, LastPacketSeconds: packet.Seconds,
					PacketCount: 1, EncodedBytes: packet.Bytes,
				})
				last = &turns[len(turns)-1]
			} else {
				if last.Team == "unknown" && packet.Team != "unknown" {
					last.Team = packet.Team
				}
				last.LastPacketTick = packet.Tick
				last.LastPacketSeconds = packet.Seconds
				last.PacketCount++
				last.EncodedBytes += packet.Bytes
			}
		}
	}
	for i := range turns {
		if turns[i].PeriodIndex >= 0 && tickRate > 0 {
			turns[i].SecondsFromPeriodStart = float64(turns[i].FirstPacketTick-turns[i].PeriodStartTick) / tickRate
		}
	}
	sort.SliceStable(turns, func(i, j int) bool {
		if turns[i].FirstPacketSeconds == turns[j].FirstPacketSeconds {
			if turns[i].SteamID64 == turns[j].SteamID64 {
				return turns[i].ClientSlot < turns[j].ClientSlot
			}
			return turns[i].SteamID64 < turns[j].SteamID64
		}
		return turns[i].FirstPacketSeconds < turns[j].FirstPacketSeconds
	})
	if turns == nil {
		return []VoiceTurn{}
	}
	return turns
}

// External decoder output is advisory until a real, non-empty WAV was created.
// The extractor sometimes logs errors but exits zero unless this flag is set.
func decodeDemoVoice(decoder, demoPath, outputDir string, mode VoiceMode) ([]string, error) {
	if decoder == "" {
		decoder = "csgove"
	}
	path, err := exec.LookPath(decoder)
	if err != nil {
		return nil, fmt.Errorf("WAV export needs csgove: supply -voice-extractor <path> (or use -voice index): %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	absoluteDemo, err := filepath.Abs(demoPath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, path, "-exit-on-first-error", "-mode", string(mode), "-output", outputDir, absoluteDemo)
	// The CELT decoder loads native DLLs from the executable's directory on
	// Windows. Unix builds require LD_LIBRARY_PATH / DYLD_LIBRARY_PATH.
	command.Dir = filepath.Dir(path)
	command.Env = os.Environ()
	if runtime.GOOS == "linux" && os.Getenv("LD_LIBRARY_PATH") == "" {
		command.Env = append(command.Env, "LD_LIBRARY_PATH="+command.Dir)
	}
	if runtime.GOOS == "darwin" && os.Getenv("DYLD_LIBRARY_PATH") == "" {
		command.Env = append(command.Env, "DYLD_LIBRARY_PATH="+command.Dir)
	}
	output, err := command.CombinedOutput()
	if err != nil {
		tail := output
		if len(tail) > 3000 {
			tail = tail[len(tail)-3000:]
		}
		return nil, fmt.Errorf("csgove failed: %w; output: %s", err, strings.TrimSpace(string(tail)))
	}
	files, err := filepath.Glob(filepath.Join(outputDir, "*.wav"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("csgove reported success but produced no WAV despite voice packets")
	}
	var names []string
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		info, statErr := f.Stat()
		header := make([]byte, 12)
		_, readErr := f.Read(header)
		f.Close()
		if statErr != nil {
			return nil, statErr
		}
		if readErr != nil || info.Size() <= 44 ||
			!bytes.Equal(header[:4], []byte("RIFF")) || !bytes.Equal(header[8:12], []byte("WAVE")) {
			return nil, fmt.Errorf("decoder generated an invalid WAV: %s", filepath.Base(file))
		}
		names = append(names, filepath.Base(file))
	}
	sort.Strings(names)
	return names, nil
}

// Voice data is stored alongside, not inside, pregame/full REC directories.
// A failed scan or decoder never replaces a previous successfully published
// voice export. Round identity comes from the encoder's classified rounds.
func runVoice(demoPath string, opts Options) error {
	m, packets, err := scanVoicePackets(demoPath)
	if err != nil {
		return err
	}
	if opts.MapName != "" {
		m.Map = opts.MapName
	}
	if m.Map == "" {
		return fmt.Errorf("voice: missing map name (use -map)")
	}
	demoName := safePathComponent(m.Demo)
	mapName := safePathComponent(m.Map)
	roundMode := opts.Mode
	if roundMode == ModeAll {
		roundMode = ModeFull
	}
	roundFile := filepath.Join(opts.OutputRoot, string(roundMode), mapName, demoName, "rounds.json")
	data, err := os.ReadFile(roundFile)
	if err != nil {
		return fmt.Errorf("read classified rounds for voice alignment: %w", err)
	}
	var phases PhaseManifest
	if err := json.Unmarshal(data, &phases); err != nil {
		return fmt.Errorf("parse classified rounds for voice alignment: %w", err)
	}
	m.RoundReference = filepath.ToSlash(filepath.Join(string(roundMode), mapName, demoName, "rounds.json"))
	m.Turns = joinVoicePackets(packets, phases.Periods, m.TickRate)
	m.AudioMode = opts.Voice

	stage, target, err := stageModeOutput(opts.OutputRoot, PlaybackMode("voice"), m.Map, m.Demo)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if len(packets) > 0 && (opts.Voice == VoiceSplitFull || opts.Voice == VoiceSingleFull) {
		m.AudioFiles, err = decodeDemoVoice(opts.VoiceExtractor, demoPath, stage, opts.Voice)
		if err != nil {
			return err
		}
		m.Status = "wav_exported"
	}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "voice.json"), append(body, '\n'), 0644); err != nil {
		return err
	}
	if err := commitModeOutput(stage, target); err != nil {
		return err
	}
	return nil
}
