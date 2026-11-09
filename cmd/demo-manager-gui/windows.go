//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

func openDesktopWindow(url string) error {
	var candidates []string
	if path, err := exec.LookPath("msedge.exe"); err == nil {
		candidates = append(candidates, path)
	}
	for _, name := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		base := os.Getenv(name)
		if base != "" {
			if name == "LocalAppData" {
				candidates = append(candidates, filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"))
			} else {
				candidates = append(candidates, filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
	}
	// Edge --app creates a dedicated application window without URL bar or
	// shell. Edge is included on typical current Windows installations.
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			continue
		}
		cmd := exec.Command(candidate, "--new-window", "--app="+url, "--window-size=1320,850", "--no-first-run")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	// If Edge is missing/disabled, use the user's system default browser.
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot open Edge or default browser: %w", err)
	}
	go cmd.Wait()
	return nil
}

func showLaunchError(title, message string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	box := user32.NewProc("MessageBoxW")
	titleP, _ := syscall.UTF16PtrFromString(title)
	msgP, _ := syscall.UTF16PtrFromString(message)
	_, _, _ = box.Call(0, uintptr(unsafe.Pointer(msgP)), uintptr(unsafe.Pointer(titleP)), 0x10)
}
