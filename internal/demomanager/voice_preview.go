package demomanager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hx-w/minidemo-encoder/internal/parser"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A voice index lists packet timings, not playable audio.
type ReplayVoiceSource struct {
	ConfiguredMode parser.VoiceMode `json:"configured_mode"`
	ExportMode     parser.VoiceMode `json:"export_mode,omitempty"`
	Status         string           `json:"status"`
	Packets        int              `json:"packets"`
	WAVFiles       int              `json:"wav_files"`
	DecoderReady   bool             `json:"decoder_ready"`
	Message        string           `json:"message"`
}
type ReplayGameVoicePlan struct {
	Status  string `json:"status"`
	Clips   int    `json:"clips"`
	Missing int    `json:"missing"`
	Managed bool   `json:"managed"`
	Message string `json:"message"`
}

func localVoiceFile(root, name string, minBytes int64) bool {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") {
		return false
	}
	info, err := os.Lstat(filepath.Join(root, name))
	return err == nil && info.Mode().IsRegular() && info.Size() > minBytes
}
func validDemoWAV(root, name string) bool {
	if !localVoiceFile(root, name, 44) {
		return false
	}
	f, err := os.Open(filepath.Join(root, name))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE"))
}
func boundedJSON(path string, max int64, target interface{}) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > max {
		return fmt.Errorf("unexpected voice JSON size or type")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > max {
		return errors.New("voice manifest exceeds limit")
	}
	return json.Unmarshal(raw, target)
}
func (c *Config) voiceDecoderReady() bool {
	name := c.VoiceExtractor
	if name == "" {
		name = "csgove"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return false
	}
	info, err := os.Lstat(p)
	return err == nil && info.Mode().IsRegular()
}
func (c *Config) InspectVoiceSource(mapName, demoName string) ReplayVoiceSource {
	preview := ReplayVoiceSource{ConfiguredMode: c.VoiceMode, Status: "missing", DecoderReady: c.voiceDecoderReady(), Message: "没有语音解析结果；安装 REC 不会自动生成游戏语音"}
	root := filepath.Join(c.OutputDir, "voice", mapName, demoName)
	var manifest struct {
		Status      string           `json:"status"`
		AudioMode   parser.VoiceMode `json:"audio_mode"`
		PacketCount int              `json:"packet_count"`
		AudioFiles  []string         `json:"audio_files"`
	}
	if err := boundedJSON(filepath.Join(root, "voice.json"), 32<<20, &manifest); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			preview.Status = "invalid"
			preview.Message = "语音索引无法读取：" + err.Error()
		}
		return preview
	}
	preview.ExportMode = manifest.AudioMode
	preview.Packets = manifest.PacketCount
	if manifest.PacketCount == 0 || manifest.Status == "no_voice_packets" {
		preview.Status = "no-packets"
		preview.Message = "这份 Demo 未检测到语音包，无法生成声音"
		return preview
	}
	if manifest.AudioMode == parser.VoiceIndex {
		preview.Status = "index"
		preview.Message = "仅有语音时间与说话者索引，不能播放；需要先解码音频"
		return preview
	}
	if manifest.AudioMode == parser.VoiceSplitFull || manifest.AudioMode == parser.VoiceSingleFull {
		for _, name := range manifest.AudioFiles {
			if !strings.EqualFold(filepath.Ext(name), ".wav") || !validDemoWAV(root, name) {
				preview.Status = "invalid"
				preview.Message = "WAV 清单存在缺失或无效文件，请重新解码"
				return preview
			}
			preview.WAVFiles++
		}
		if preview.WAVFiles > 0 {
			preview.Status = "wav-ready"
			preview.Message = "已生成 WAV，但尚不是 bot_replay 所需的逐句声音 + voice_info.json"
			return preview
		}
	}
	preview.Status = "invalid"
	preview.Message = "语音解析结果无可播放的音频文件"
	return preview
}
func (c *Config) InspectGameVoice(mode, mapName, demoName string) ReplayGameVoicePlan {
	preview := ReplayGameVoicePlan{Status: "missing", Message: "游戏中未安装语音"}
	if c.GameDir == "" {
		return preview
	}
	root := filepath.Join(c.GameDir, "sound", "botrec", mode, mapName, demoName)
	preview.Managed = localVoiceFile(root, voiceOwnershipFile, 16)
	var rounds []struct {
		Round    int `json:"round"`
		Speeches []struct {
			FileName string `json:"file_name"`
		} `json:"speeches"`
	}
	if err := boundedJSON(filepath.Join(root, "voice_info.json"), 32<<20, &rounds); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			preview.Status = "invalid"
			preview.Message = "游戏语音清单无效：" + err.Error()
		}
		return preview
	}
	seen := make(map[string]bool)
	for _, round := range rounds {
		if round.Round <= 0 {
			preview.Missing++
			continue
		}
		for _, speech := range round.Speeches {
			key := fmt.Sprintf("%d:%s", round.Round, speech.FileName)
			if seen[key] {
				continue
			}
			seen[key] = true
			ext := strings.ToLower(filepath.Ext(speech.FileName))
			if ext != ".mp3" && ext != ".wav" {
				preview.Missing++
				continue
			}
			found := false
			for _, team := range []string{"t", "ct"} {
				if localVoiceFile(filepath.Join(root, fmt.Sprintf("round%d", round.Round), team), speech.FileName, 128) {
					found = true
				}
			}
			if found {
				preview.Clips++
			} else {
				preview.Missing++
			}
		}
	}
	switch {
	case preview.Clips == 0:
		preview.Status = "invalid"
		preview.Message = "已找到语音清单，但没有可用声音片段"
	case preview.Missing > 0:
		preview.Status = "partial"
		preview.Message = "部分声音文件缺失；已有文件可能播放"
	default:
		preview.Status = "ready"
		preview.Message = "找到声音清单及音频；客户端仍需拥有相同声音资源才能听到"
	}
	return preview
}
