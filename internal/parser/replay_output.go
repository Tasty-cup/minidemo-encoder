package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	dem "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs"
)

// ReplayOutputIdentity reads only the CS:GO header. It returns the exact
// map/demo components used by the encoder and by bot_replay.
func ReplayOutputIdentity(demoPath string) (mapName, demoName string, err error) {
	file, err := os.Open(demoPath)
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	var magic [8]byte
	n, readErr := file.Read(magic[:])
	if readErr != nil || n != len(magic) || strings.TrimRight(string(magic[:]), "\x00") != "HL2DEMO" {
		return "", "", fmt.Errorf("not a CS:GO HL2DEMO recording: %s", demoPath)
	}
	if _, err = file.Seek(0, 0); err != nil {
		return "", "", err
	}
	p := dem.NewParser(file)
	defer p.Close()
	header, err := p.ParseHeader()
	if err != nil {
		return "", "", fmt.Errorf("demo header: %w", err)
	}
	if header.MapName == "" {
		return "", "", fmt.Errorf("demo map name is empty: %s", demoPath)
	}
	return safePathComponent(header.MapName), safePathComponent(strings.TrimSuffix(filepath.Base(demoPath), filepath.Ext(demoPath))), nil
}

// ValidateReplayModeDir checks the existing schema contract before publishing
// files into a live SourceMod data directory.
func ValidateReplayModeDir(path string, mode PlaybackMode) error {
	if mode != ModeFull && mode != ModePreGame {
		return fmt.Errorf("unsupported install mode %q", mode)
	}
	return validateModeOutput(path, mode)
}
