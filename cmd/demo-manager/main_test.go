package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
)

func TestMenuSetupInstallUninstallFromScriptedInput(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "Counter-Strike Global Offensive")
	game := filepath.Join(parent, "csgo")
	lib := filepath.Join(root, "Demo 库")
	for _, dir := range []string{game, lib} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(lib, "hello.dem")
	if err := os.WriteFile(src, []byte("HL2DEMO\x00test bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "private", "manager.json")
	// Select game, library, install indexed demo, uninstall managed demo, exit.
	input := strings.Join([]string{
		"1", parent, "2", lib, "5", "1", "y", "6", "1", "y", "0",
	}, "\n") + "\n"
	var screen bytes.Buffer
	ui := &console{
		in:  bufio.NewScanner(strings.NewReader(input)),
		out: &screen, cfg: demomanager.DefaultConfig(root), configPath: configPath,
	}
	ui.run()
	if !strings.Contains(screen.String(), "安装完成") || !strings.Contains(screen.String(), "已卸载") {
		t.Fatalf("scripted menu did not perform actions: %s", screen.String())
	}
	if _, err := os.Stat(filepath.Join(game, "hello.dem")); !os.IsNotExist(err) {
		t.Fatalf("installed demo not removed after uninstall: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("manager altered original library demo")
	}
	cfg, err := demomanager.Load(configPath, root)
	if err != nil || demomanager.PathKey(cfg.GameDir) != demomanager.PathKey(game) || demomanager.PathKey(cfg.LibraryDir) != demomanager.PathKey(lib) || len(cfg.Installs) != 0 {
		t.Fatalf("menu settings not saved: %+v %v", cfg, err)
	}
}

func TestMenuEOFExitsWithoutSpinning(t *testing.T) {
	ui := &console{
		in:         bufio.NewScanner(strings.NewReader("")),
		out:        &bytes.Buffer{},
		cfg:        demomanager.DefaultConfig(t.TempDir()),
		configPath: filepath.Join(t.TempDir(), "manager.json"),
	}
	ui.run()
	if !ui.closed {
		t.Fatal("EOF must exit the manager")
	}
}
