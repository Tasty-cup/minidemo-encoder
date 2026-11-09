//go:build windows

package gui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func chooseFolder(initial string) (string, error) {
	if len(initial) > 4096 {
		return "", fmt.Errorf("folder path too long")
	}
	initial = strings.Trim(initial, "\"")
	if initial == "" {
		initial, _ = os.UserHomeDir()
	}
	if info, err := os.Stat(initial); err != nil || !info.IsDir() {
		initial, _ = os.UserHomeDir()
	}
	escaped := strings.ReplaceAll(initial, "'", "''")
	script := "$ErrorActionPreference='Stop'; " +
		"[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false); " +
		"Add-Type -AssemblyName System.Windows.Forms; " +
		"$owner=New-Object System.Windows.Forms.Form; " +
		"$owner.ShowInTaskbar=$false; $owner.Opacity=0; $owner.TopMost=$true; " +
		"$owner.Show(); " +
		"$dialog=New-Object System.Windows.Forms.FolderBrowserDialog; " +
		"$dialog.Description='Choose a folder'; " +
		"$dialog.SelectedPath='" + escaped + "'; " +
		"if ($dialog.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) " +
		"{ [Console]::Write($dialog.SelectedPath) }; $owner.Close(); $owner.Dispose()"
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("Windows folder picker failed: %w; %s", err, strings.TrimSpace(string(b)))
	}
	p := strings.TrimSpace(string(b))
	if p == "" {
		return "", nil
	}
	absolute, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return absolute, nil
}
