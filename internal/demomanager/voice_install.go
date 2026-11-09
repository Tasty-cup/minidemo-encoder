package demomanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hx-w/minidemo-encoder/internal/parser"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// VoiceInstallResult describes newly published SourceMod-compatible audio,
// not the independent voice.json packet index.
type VoiceInstallResult struct {
	Mode        parser.PlaybackMode `json:"mode"`
	Clips       int                 `json:"clips"`
	Skipped     int                 `json:"skipped"`
	Destination string              `json:"destination"`
}

const voiceOwnershipFile = ".demo_studio_voice_install.json"

type voiceOwnership struct {
	Version int                 `json:"version"`
	Mode    parser.PlaybackMode `json:"mode"`
	Map     string              `json:"map"`
	Demo    string              `json:"demo"`
	Files   []ReplayFile        `json:"files"`
}
type voiceSpeech struct {
	PlayerName string  `json:"player_name"`
	FileName   string  `json:"file_name"`
	StartTime  float64 `json:"start_time"`
	Duration   float64 `json:"duration"`
	IsAlive    bool    `json:"is_alive"`
}
type voiceRound struct {
	Round    int           `json:"round"`
	Speeches []voiceSpeech `json:"speeches"`
}
type voiceClipTask struct {
	wave        string
	destination string
	start       float64
	duration    float64
}

// The raw voice packet stream does not reliably retain team assignment for
// every speaker. A REC for roundN/T or CT is authoritative about which bot
// will actually play that speaker's audio during the replay.
func (c *Config) voiceTeamsFromREC(mode parser.PlaybackMode, mapName, demoName string) map[string]string {
	result := make(map[string]string)
	base := filepath.Join(c.OutputDir, string(mode), mapName, demoName)
	rounds, err := os.ReadDir(base)
	if err != nil {
		return result
	}
	for _, roundDir := range rounds {
		if !roundDir.IsDir() || !validReplayRoundDir(roundDir.Name()) {
			continue
		}
		number, err := strconv.Atoi(roundDir.Name()[5:])
		if err != nil {
			continue
		}
		directory := filepath.Join(base, roundDir.Name())
		teams, err := os.ReadDir(directory)
		if err != nil {
			continue
		}
		for _, teamDir := range teams {
			if !teamDir.IsDir() {
				continue
			}
			team := strings.ToUpper(teamDir.Name())
			if team != "T" && team != "CT" {
				continue
			}
			recs, err := os.ReadDir(filepath.Join(directory, teamDir.Name()))
			if err != nil {
				continue
			}
			for _, rec := range recs {
				if !rec.Type().IsRegular() || !strings.EqualFold(filepath.Ext(rec.Name()), ".rec") {
					continue
				}
				speaker := strings.TrimSuffix(rec.Name(), filepath.Ext(rec.Name()))
				key := fmt.Sprintf("%d|%s", number, strings.ToLower(speaker))
				if previous, exists := result[key]; exists && previous != team {
					result[key] = "" // ambiguous: never invent which bot should speak
				} else if !exists {
					result[key] = team
				}
			}
		}
	}
	return result
}

func safeExistingVoiceRoot(gameDir string) (string, error) {
	game, err := filepath.EvalSymlinks(gameDir)
	if err != nil {
		return "", err
	}
	root := filepath.Join(gameDir, "sound", "botrec")
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(game, real)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("声音目录不在配置的游戏根目录内")
	}
	return real, nil
}
func verifyVoicePath(root, target string, required bool) error {
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("游戏语音目录越过 sound/botrec 根目录")
	}
	cursor := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cursor = filepath.Join(cursor, part)
		info, err := os.Lstat(cursor)
		if errors.Is(err, os.ErrNotExist) {
			if required {
				return fmt.Errorf("语音目录不存在：%s", cursor)
			}
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("游戏语音目录被文件或链接替换：%s", cursor)
		}
	}
	return nil
}

// voiceWAVSteamID accepts both the older SteamID64.wav format and the
// upstream csgove split-full format: <demo>_<player>_<SteamID64>.wav.
// Player names can contain underscores, so only the final suffix is an ID.
func voiceWAVSteamID(filename string) (uint64, error) {
	stem := strings.TrimSuffix(filename, filepath.Ext(filename))
	if i := strings.LastIndexByte(stem, '_'); i >= 0 {
		stem = stem[i+1:]
	}
	if len(stem) != 17 {
		return 0, errors.New("文件名末尾缺少 17 位 SteamID64")
	}
	steamID, err := strconv.ParseUint(stem, 10, 64)
	if err != nil || steamID == 0 {
		return 0, errors.New("文件名 SteamID64 无效")
	}
	return steamID, nil
}
func voiceFFmpeg() (string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", fmt.Errorf("安装游戏语音需要 ffmpeg.exe（需要包含 MP3 编码器）: %w", err)
	}
	return ffmpeg, nil
}
func runVoiceClipBatch(ctx context.Context, ffmpeg string, tasks []voiceClipTask) error {
	if len(tasks) == 0 {
		return nil
	}
	earliest := tasks[0].start
	for _, clip := range tasks {
		if clip.start < earliest {
			earliest = clip.start
		}
	}
	branches := make([]string, 0, len(tasks))
	filters := make([]string, 0, len(tasks)+1)
	for i := range tasks {
		branches = append(branches, fmt.Sprintf("[v%d]", i))
	}
	filters = append(filters, fmt.Sprintf("[0:a]asplit=%d%s", len(tasks), strings.Join(branches, "")))
	for i, clip := range tasks {
		start := clip.start - earliest
		if start < 0 {
			start = 0
		}
		filters = append(filters, fmt.Sprintf("[v%d]atrim=start=%.6f:duration=%.6f,asetpts=PTS-STARTPTS[out%d]", i, start, clip.duration, i))
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-ss", strconv.FormatFloat(earliest, 'f', 6, 64), "-i", tasks[0].wave, "-filter_complex", strings.Join(filters, ";")}
	for i, clip := range tasks {
		args = append(args, "-map", fmt.Sprintf("[out%d]", i), "-vn", "-c:a", "libmp3lame", "-ar", "22050", "-ac", "1", "-b:a", "48k", clip.destination)
	}
	command := exec.CommandContext(ctx, ffmpeg, args...)
	output, err := command.CombinedOutput()
	if err != nil {
		if len(output) > 3000 {
			output = output[len(output)-3000:]
		}
		return fmt.Errorf("ffmpeg 语音片段转换失败：%w：%s", err, strings.TrimSpace(string(output)))
	}
	for _, clip := range tasks {
		stat, err := os.Lstat(clip.destination)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() < 200 {
			return fmt.Errorf("语音片段未正确生成：%s：%v", filepath.Base(clip.destination), err)
		}
	}
	return nil
}

// InstallVoicePack makes one sound/botrec/{full|pregame}/{map}/{demo} preset.
// It is atomic, refuses overwrite, and never alters REC or source WAV files.
// All source audio must be the decoder's demo-time-aligned split-full WAVs.
func (c *Config) InstallVoicePack(ctx context.Context, demoPath string, mode parser.PlaybackMode, progress func(done, total int)) (VoiceInstallResult, error) {
	if mode != parser.ModeFull && mode != parser.ModePreGame {
		return VoiceInstallResult{}, errors.New("请选择 full 或 pregame 语音模式")
	}
	if c.GameDir == "" || c.OutputDir == "" {
		return VoiceInstallResult{}, errors.New("请先配置游戏目录和解析输出目录")
	}
	mapName, demoName, err := parser.ReplayOutputIdentity(demoPath)
	if err != nil {
		return VoiceInstallResult{}, err
	}
	source := c.InspectVoiceSource(mapName, demoName)
	if source.Status != "wav-ready" || source.ExportMode != parser.VoiceSplitFull {
		return VoiceInstallResult{}, errors.New("需要先用 split-full 模式解码出每位玩家的完整时间轴 WAV；仅 index 或 single-full 无法还原分人的游戏语音")
	}
	ffmpeg, err := voiceFFmpeg()
	if err != nil {
		return VoiceInstallResult{}, err
	}
	root, err := safeExistingVoiceRoot(c.GameDir)
	if err != nil {
		return VoiceInstallResult{}, err
	}
	dest := filepath.Join(root, string(mode), mapName, demoName)
	if err := verifyVoicePath(root, dest, false); err != nil {
		return VoiceInstallResult{}, err
	}
	if _, err := os.Lstat(dest); err == nil {
		return VoiceInstallResult{}, fmt.Errorf("游戏语音已存在，拒绝覆盖：%s", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return VoiceInstallResult{}, err
	}
	srcRoot := filepath.Join(c.OutputDir, "voice", mapName, demoName)
	var manifest parser.VoiceManifest
	if err := boundedJSON(filepath.Join(srcRoot, "voice.json"), 32<<20, &manifest); err != nil {
		return VoiceInstallResult{}, err
	}
	wavByID := make(map[uint64]string)
	for _, name := range manifest.AudioFiles {
		if !validDemoWAV(srcRoot, name) {
			return VoiceInstallResult{}, fmt.Errorf("WAV 不可用：%s", name)
		}
		steamID, err := voiceWAVSteamID(name)
		if err != nil {
			return VoiceInstallResult{}, fmt.Errorf("无法识别分人 WAV 的 SteamID64（%s）：%w", name, err)
		}
		if previous, exists := wavByID[steamID]; exists {
			return VoiceInstallResult{}, fmt.Errorf("同一 SteamID64 存在多个分人 WAV（%s、%s），拒绝误配语音", filepath.Base(previous), name)
		}
		wavByID[steamID] = filepath.Join(srcRoot, name)
	}
	if len(wavByID) == 0 {
		return VoiceInstallResult{}, errors.New("解码器没有生成以 SteamID64 命名的分人 WAV，无法配对语音")
	}
	speakerTeams := c.voiceTeamsFromREC(mode, mapName, demoName)
	if len(speakerTeams) == 0 && mode == parser.ModePreGame {
		// Pregame may be absent while its full recording still identifies the
		// same players and teams in each official round.
		speakerTeams = c.voiceTeamsFromREC(parser.ModeFull, mapName, demoName)
	}
	// Stage directly below sound/botrec so rename is atomic on Windows too.
	stage, err := os.MkdirTemp(root, ".voice-install-*")
	if err != nil {
		return VoiceInstallResult{}, err
	}
	defer os.RemoveAll(stage)
	rounds := make(map[int][]voiceSpeech)
	var tasks []voiceClipTask
	skipped := 0
	for _, turn := range manifest.Turns {
		if turn.Round <= 0 || turn.PeriodKind != "official" || turn.PlayerName == "" ||
			turn.SteamID64 == 0 || turn.FirstPacketSeconds < 0 || turn.SecondsFromPeriodStart < 0 {
			skipped++
			continue
		}
		team, found := speakerTeams[fmt.Sprintf("%d|%s", turn.Round, strings.ToLower(turn.PlayerName))]
		if found && team == "" {
			skipped++
			continue
		} // conflicting REC teams
		if !found {
			// Without an indexed REC, use a trustworthy team in voice.json,
			// but never guess T/CT when the packet team was unknown.
			team = turn.Team
		}
		if team != "T" && team != "CT" {
			skipped++
			continue
		}
		wave, ok := wavByID[turn.SteamID64]
		if !ok {
			skipped++
			continue
		}
		duration := turn.LastPacketSeconds - turn.FirstPacketSeconds + 0.08
		if duration < 0.09 {
			duration = 0.09
		}
		if duration > 45.0 || turn.FirstPacketSeconds+duration > manifest.DemoSeconds+1.0 {
			skipped++
			continue
		}
		fileName := fmt.Sprintf("speech_%06d.mp3", len(tasks)+1)
		directory := filepath.Join(stage, fmt.Sprintf("round%d", turn.Round), strings.ToLower(team))
		if err := os.MkdirAll(directory, 0755); err != nil {
			return VoiceInstallResult{}, err
		}
		tasks = append(tasks, voiceClipTask{wave: wave, destination: filepath.Join(directory, fileName), start: turn.FirstPacketSeconds, duration: duration})
		rounds[turn.Round] = append(rounds[turn.Round], voiceSpeech{PlayerName: turn.PlayerName, FileName: fileName, StartTime: turn.SecondsFromPeriodStart, Duration: duration, IsAlive: turn.LifeState == "alive"})
		if len(tasks) > 10000 {
			return VoiceInstallResult{}, errors.New("单个游戏语音预设超过10000段，拒绝生成")
		}
	}
	if len(tasks) == 0 {
		return VoiceInstallResult{}, errors.New("找不到可映射到比赛正式回合/分人 WAV 的语音段（可能缺少声音、SteamID 或时间标记）")
	}
	// Each process converts at most 12 nearby turns from one player's WAV.
	// Running thousands of separate ffmpeg processes is unnecessarily expensive.
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].wave == tasks[j].wave {
			return tasks[i].start < tasks[j].start
		}
		return tasks[i].wave < tasks[j].wave
	})
	if progress != nil {
		progress(0, len(tasks))
	}
	for i := 0; i < len(tasks); {
		end := i + 1
		for end < len(tasks) && end-i < 12 && tasks[end].wave == tasks[i].wave && tasks[end].start-tasks[i].start <= 45.0 {
			end++
		}
		if err := runVoiceClipBatch(ctx, ffmpeg, tasks[i:end]); err != nil {
			return VoiceInstallResult{}, err
		}
		i = end
		if progress != nil {
			progress(i, len(tasks))
		}
	}
	numbers := make([]int, 0, len(rounds))
	for n := range rounds {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	records := make([]voiceRound, 0, len(numbers))
	for _, number := range numbers {
		clips := rounds[number]
		sort.SliceStable(clips, func(i, j int) bool { return clips[i].StartTime < clips[j].StartTime })
		records = append(records, voiceRound{Round: number, Speeches: clips})
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return VoiceInstallResult{}, err
	}
	if err := os.WriteFile(filepath.Join(stage, "voice_info.json"), data, 0644); err != nil {
		return VoiceInstallResult{}, err
	}
	// Record exact hashes before publication. This lets the GUI safely
	// uninstall only files it generated, never an arbitrary existing voice
	// preset or recordings modified by someone after installation.
	files, err := scanInstalledReplay(stage)
	if err != nil {
		return VoiceInstallResult{}, err
	}
	marker := voiceOwnership{Version: 1, Mode: mode, Map: mapName, Demo: demoName, Files: files}
	metadata, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return VoiceInstallResult{}, err
	}
	if err := os.WriteFile(filepath.Join(stage, voiceOwnershipFile), metadata, 0644); err != nil {
		return VoiceInstallResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return VoiceInstallResult{}, err
	}
	if err := verifyVoicePath(root, filepath.Dir(dest), true); err != nil {
		return VoiceInstallResult{}, err
	}
	if _, err := os.Lstat(dest); err == nil {
		return VoiceInstallResult{}, errors.New("生成期间目标目录已被占用，拒绝覆盖")
	} else if !errors.Is(err, os.ErrNotExist) {
		return VoiceInstallResult{}, err
	}
	if err := os.Rename(stage, dest); err != nil {
		return VoiceInstallResult{}, err
	}
	return VoiceInstallResult{Mode: mode, Clips: len(tasks), Skipped: skipped, Destination: dest}, nil
}
func VoiceInstallTimeout() time.Duration { return 90 * time.Minute }
