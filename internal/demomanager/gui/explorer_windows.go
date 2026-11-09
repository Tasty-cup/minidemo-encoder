//go:build windows

package gui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Use Windows Explorer directly (never cmd.exe /c or PowerShell) so file
// names are data, not shell syntax. All paths are validated by explorerTarget.
func openExplorer(path string, selectFile bool) error {
	explorer := filepath.Join(os.Getenv("WINDIR"), "explorer.exe")
	info, err := os.Stat(explorer)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("找不到 Windows Explorer (%s)", explorer)
	}
	args := []string{path}
	if selectFile {
		args = []string{"/select,", path}
	}
	cmd := exec.Command(explorer, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
