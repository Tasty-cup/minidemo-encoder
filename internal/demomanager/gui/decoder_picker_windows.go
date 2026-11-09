//go:build windows

package gui

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

func chooseDecoder() (string, error) {
	script := `[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false); Add-Type -AssemblyName System.Windows.Forms; $owner=New-Object System.Windows.Forms.Form; $owner.ShowInTaskbar=$false; $owner.Opacity=0; $owner.TopMost=$true; $owner.Show(); $dialog=New-Object System.Windows.Forms.OpenFileDialog; $dialog.Title='Choose csgove.exe'; $dialog.Filter='csgove executable (csgove.exe)|csgove.exe'; if ($dialog.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Write($dialog.FileName) }; $owner.Close(); $owner.Dispose()`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("无法打开解码器选择窗口：%w: %s", err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}
