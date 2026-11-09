//go:build windows

package demomanager

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

// Hold an actual Windows directory handle without FILE_SHARE_DELETE. This
// reproduces the same category of failure as a live CS:GO/SourceMod reader.
func openDirectoryWithoutDeleteShare(t *testing.T, path string) syscall.Handle {
	t.Helper()
	u, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(u, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestUninstallReplayRetriesReleasedWindowsDirectoryHandle(t *testing.T) {
	c, config, demo, _ := replayFixture(t)
	installed, err := c.InstallReplay(demo, parser.ModeFull, config)
	if err != nil {
		t.Fatal(err)
	}
	dest := installed[0].Destination
	h := openDirectoryWithoutDeleteShare(t, dest)
	closed := make(chan struct{})
	go func() {
		time.Sleep(350 * time.Millisecond)
		_ = syscall.CloseHandle(h)
		close(closed)
	}()
	err = c.UninstallReplay(dest, config)
	<-closed
	if err != nil {
		t.Fatalf("transient Windows lock was not retried: %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("installed replay should be removed: %v", err)
	}
	if _, err := os.Stat(installed[0].Source); err != nil {
		t.Fatalf("original parsed replay was modified: %v", err)
	}
}

func TestUninstallReplayPersistentWindowsLockRetainsReplayAndRegistry(t *testing.T) {
	c, config, demo, _ := replayFixture(t)
	installed, err := c.InstallReplay(demo, parser.ModeFull, config)
	if err != nil {
		t.Fatal(err)
	}
	dest := installed[0].Destination
	h := openDirectoryWithoutDeleteShare(t, dest)
	err = c.UninstallReplay(dest, config)
	if err == nil || !strings.Contains(err.Error(), "无法卸载回放") {
		t.Fatalf("expected a useful lock error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "round1", "T", "p1.rec")); err != nil {
		t.Fatalf("locked REC was altered: %v", err)
	}
	if _, ok := c.ReplayInstalls[pathKey(dest)]; !ok {
		t.Fatal("failed uninstall lost installation registry")
	}
	if err := syscall.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	if err := c.UninstallReplay(dest, config); err != nil {
		t.Fatalf("uninstall after release: %v", err)
	}
}
