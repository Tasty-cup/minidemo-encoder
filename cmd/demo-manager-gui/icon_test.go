package main

import (
	"encoding/binary"
	"os"
	"testing"
)

// The Windows GUI resource is intentionally checked in so a normal Go build
// preserves the app's branded icon without requiring a Python or RC toolchain.
func TestWindowsAppIconResources(t *testing.T) {
	ico, err := os.ReadFile("resources/demo-studio.ico")
	if err != nil {
		t.Fatal(err)
	}
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:2]) != 0 ||
		binary.LittleEndian.Uint16(ico[2:4]) != 1 ||
		binary.LittleEndian.Uint16(ico[4:6]) < 8 {
		t.Fatal("Demo Studio Windows icon must contain multiple image resolutions")
	}
	syso, err := os.Stat("demo_studio_windows.syso")
	if err != nil {
		t.Fatal(err)
	}
	if syso.Size() < 1000 {
		t.Fatal("Windows resource object is missing its icon payload")
	}
}
