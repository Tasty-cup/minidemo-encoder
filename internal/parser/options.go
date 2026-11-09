package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// PlaybackMode matches bot_replay.sp's GetModeBasePath() directory convention.
type PlaybackMode string

const (
	ModePreGame PlaybackMode = "pregame"
	ModeFull    PlaybackMode = "full"
	ModeAll     PlaybackMode = "all"
)

type Options struct {
	Mode           PlaybackMode
	OutputRoot     string
	MapName        string    // Optional override for demos without a usable map header.
	Voice          VoiceMode // Optional voice index or audio extraction, independent of replay modes.
	VoiceExtractor string    // Path to csgove; required for audio when it is not in PATH.
}

func (o Options) normalized() (Options, error) {
	if o.Mode == "" {
		o.Mode = ModeAll
	}
	if o.Mode != ModeFull && o.Mode != ModePreGame && o.Mode != ModeAll {
		return o, fmt.Errorf("unsupported mode %q (use pregame, full or all)", o.Mode)
	}
	if o.OutputRoot == "" {
		o.OutputRoot = "output"
	}
	if o.Voice == "" {
		o.Voice = VoiceOff
	}
	switch o.Voice {
	case VoiceOff, VoiceIndex, VoiceSplitFull, VoiceSingleFull:
	default:
		return o, fmt.Errorf("unsupported voice mode %q (use off, index, split-full or single-full)", o.Voice)
	}
	return o, nil
}

// Run performs independent parses for each requested mode. The two modes have
// different start ticks and JSON schemas; they must never share mutable state.
func Run(filePath string, opts Options) error {
	var err error
	opts, err = opts.normalized()
	if err != nil {
		return err
	}
	if strings.TrimSpace(filePath) == "" {
		return fmt.Errorf("missing demo path: use -file <demo.dem>")
	}
	if opts.Mode == ModeAll {
		for _, mode := range []PlaybackMode{ModePreGame, ModeFull} {
			single := opts
			single.Mode = mode
			if err := StartWithOptions(filePath, single); err != nil {
				return fmt.Errorf("%s output: %w", mode, err)
			}
		}
	} else {
		if err := StartWithOptions(filePath, opts); err != nil {
			return err
		}
	}
	if opts.Voice != VoiceOff {
		if err := runVoice(filePath, opts); err != nil {
			return fmt.Errorf("voice output: %w", err)
		}
	}
	return nil
}

// RunVoiceOnly reuses the existing rounds.json for voice/period alignment but
// never rebuilds, opens for writing or overwrites any pregame/full REC output.
// It is useful when an existing replay has already been made read-only.
// Voice output is published atomically after a complete successful decode.
func RunVoiceOnly(filePath string, opts Options) error {
	var err error
	opts, err = opts.normalized()
	if err != nil {
		return err
	}
	if strings.TrimSpace(filePath) == "" {
		return fmt.Errorf("missing Demo path")
	}
	if opts.Voice == VoiceOff {
		return fmt.Errorf("voice-only operation requires index, split-full or single-full")
	}
	if opts.Mode == ModeAll {
		opts.Mode = ModeFull
	}
	return runVoice(filePath, opts)
}

// safePathComponent is for map/demo directory names, never for entire paths.
func safePathComponent(value string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 72 {
			break
		}
	}
	clean := strings.Trim(b.String(), "._- ")
	if clean == "" {
		return "unnamed"
	}
	return clean
}

// stageModeOutput writes a single demo to a sibling temporary folder first.
// The old successful output remains untouched if parsing or writing fails.
func stageModeOutput(root string, mode PlaybackMode, mapName, demoName string) (string, string, error) {
	parent := filepath.Join(root, string(mode), safePathComponent(mapName))
	if err := os.MkdirAll(parent, 0755); err != nil {
		return "", "", err
	}
	name := safePathComponent(demoName)
	stage, err := os.MkdirTemp(parent, "."+name+"-pending-")
	if err != nil {
		return "", "", err
	}
	return stage, filepath.Join(parent, name), nil
}

func commitModeOutput(staged, dest string) error {
	if _, err := os.Stat(dest); os.IsNotExist(err) {
		return os.Rename(staged, dest)
	} else if err != nil {
		return err
	}
	// Never remove the old output before the new one is complete.
	backup, err := os.MkdirTemp(filepath.Dir(dest), "."+filepath.Base(dest)+"-previous-")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(dest, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, dest); err != nil {
		if restoreErr := os.Rename(backup, dest); restoreErr != nil {
			return fmt.Errorf("publish: %w; restore previous output from %s: %v", err, backup, restoreErr)
		}
		return err
	}
	return os.RemoveAll(backup)
}

// validateModeOutput checks bot_replay's mode-specific contract before publish.
// PreGame purchases map players to item arrays; Full maps them to action objects.
func validateModeOutput(dir string, mode PlaybackMode) error {
	requiredJSON := []string{
		"purchases.json", "purchases_raw.json", "money.json",
		"c4_holders.json", "spawns.json", "players_info.json",
		"rounds.json", "demo_info.json",
	}
	if mode == ModeFull {
		requiredJSON = append(requiredJSON, "chat.json")
		if info, err := os.Stat(filepath.Join(dir, "freeze.txt")); err != nil || info.Size() == 0 {
			return fmt.Errorf("full mode requires non-empty freeze.txt: %v", err)
		}
	}
	for _, name := range requiredJSON {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("required output %s: %w", name, err)
		}
		if !json.Valid(data) {
			return fmt.Errorf("required output %s is invalid JSON", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "purchases.json"))
	if err != nil {
		return err
	}
	var rounds map[string]map[string]map[string]json.RawMessage
	if err := json.Unmarshal(data, &rounds); err != nil {
		return fmt.Errorf("purchases.json schema: %w", err)
	}
	for round, teams := range rounds {
		for _, team := range []string{"T", "CT"} {
			for player, value := range teams[team] {
				if mode == ModePreGame {
					var items []string
					if err := json.Unmarshal(value, &items); err != nil {
						return fmt.Errorf("%s %s %s: pregame requires item array: %w", round, team, player, err)
					}
				} else {
					var record struct {
						InitialInventory []string         `json:"initial_inventory"`
						Purchases        []PurchaseRecord `json:"purchases"`
					}
					if err := json.Unmarshal(value, &record); err != nil {
						return fmt.Errorf("%s %s %s: full requires purchase object: %w", round, team, player, err)
					}
				}
			}
		}
	}
	return nil
}
