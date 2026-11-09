package demomanager

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hx-w/minidemo-encoder/internal/parser"
)

func recFixture(t *testing.T) (string, []string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "full", "de_inferno", "fixture")
	recA := filepath.Join(root, "round1", "CT", "player.rec")
	recB := filepath.Join(root, "round2", "t", "player2.rec")
	for _, path := range []string{recA, recB} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte{0xef, 0xbe, 0xad, 0xde, 2, 0, 1, 2}, 0644); err != nil {
			t.Fatal(err)
		}
	}
	meta := filepath.Join(root, "demo_info.json")
	if err := os.WriteFile(meta, []byte(`{"name":"fixture"}`), 0644); err != nil {
		t.Fatal(err)
	}
	return root, []string{recA, recB}, meta
}

func TestRecReadOnlyProtectRestoreAndLeaveNonRecUntouched(t *testing.T) {
	root, files, meta := recFixture(t)
	beforeMeta, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	status, err := InspectRecFiles(root)
	if err != nil || status.Total != 2 || status.ReadOnly != 0 {
		t.Fatalf("initial rec status: %+v %v", status, err)
	}
	status, changed, err := SetRecFilesReadOnly([]string{root}, true)
	if err != nil || changed != 2 || status.ReadOnly != 2 {
		t.Fatalf("protect failed: %+v changed=%d err=%v", status, changed, err)
	}
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0222 != 0 {
			t.Fatalf("REC is not read-only: %s %+v %v", path, info, err)
		}
	}
	if info, err := os.Stat(meta); err != nil || info.Mode().Perm()&0200 == 0 {
		t.Fatal("JSON metadata was accidentally protected")
	}
	if content, err := os.ReadFile(meta); err != nil || string(content) != string(beforeMeta) {
		t.Fatal("JSON metadata was modified")
	}
	_, changed, err = SetRecFilesReadOnly([]string{root}, true)
	if err != nil || changed != 0 {
		t.Fatalf("protect must be idempotent: %d %v", changed, err)
	}

	// Partial state is counted correctly and clearing rec attributes is reversible.
	if err := os.Chmod(files[0], 0644); err != nil {
		t.Fatal(err)
	}
	state, err := InspectRecFiles(root)
	if err != nil || state.ReadOnly != 1 {
		t.Fatalf("mixed state: %+v %v", state, err)
	}
	state, changed, err = SetRecFilesReadOnly([]string{root}, false)
	if err != nil || changed != 1 || state.ReadOnly != 0 {
		t.Fatalf("restore failed: %+v changed=%d %v", state, changed, err)
	}
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0200 == 0 {
			t.Fatal("REC still read-only", path, err)
		}
	}
}

func TestRecProtectionPreflightRefusesUnexpectedLayoutsAndSymlinks(t *testing.T) {
	root, _, _ := recFixture(t)
	invalid := filepath.Join(root, "round3", "wrong", "player.rec")
	if err := os.MkdirAll(filepath.Dir(invalid), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte{0xef, 0xbe, 0xad, 0xde, 2}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRecFilesReadOnly([]string{root}, true); err == nil {
		t.Fatal("malformed REC team path accepted")
	}
	if err := os.Remove(invalid); err != nil {
		t.Fatal(err)
	}
	invalid = filepath.Join(root, "round3", "CT", "broken.rec")
	if err := os.MkdirAll(filepath.Dir(invalid), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte("broken"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRecFilesReadOnly([]string{root}, true); err == nil {
		t.Fatal("invalid REC magic accepted")
	}
	if err := os.Remove(invalid); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	link := filepath.Join(root, "round4")
	if err := os.Symlink(other, link); err == nil {
		if _, _, err := SetRecFilesReadOnly([]string{root}, true); err == nil {
			t.Fatal("directory link accepted")
		}
	}
}

func TestProtectedRecSourceRemainsReadOnlyAfterInstallAndCanUninstall(t *testing.T) {
	c, configPath, demo, _ := replayFixture(t)
	sources, err := c.ReplaySources(demo, parser.ModeFull)
	if err != nil {
		t.Fatal(err)
	}
	output := sources[0].Path
	t.Cleanup(func() { _, _, _ = SetRecFilesReadOnly([]string{output}, false) })
	recs, err := listRecFiles(output)
	if err != nil || len(recs) == 0 {
		t.Fatalf("fixture recs: %v %v", len(recs), err)
	}
	if _, _, err := SetRecFilesReadOnly([]string{output}, true); err != nil {
		t.Fatal(err)
	}
	records, err := c.InstallReplay(demo, parser.ModeFull, configPath)
	if err != nil {
		t.Fatal(err)
	}
	relativeRec, err := filepath.Rel(output, recs[0].path)
	if err != nil {
		t.Fatal(err)
	}
	installedFile := filepath.Join(records[0].Destination, relativeRec)
	info, err := os.Stat(installedFile)
	if err != nil || info.Mode().Perm()&0222 != 0 {
		t.Fatalf("installer did not preserve protected REC: %+v %v", info, err)
	}
	if err := c.ValidateManagedReplay(records[0]); err != nil {
		t.Fatalf("metadata-only protection should not break checksum: %v", err)
	}
	if err := c.UninstallReplay(records[0].Destination, configPath); err != nil {
		t.Fatalf("protected REC prevented uninstall: %v", err)
	}
	if _, err := os.Stat(records[0].Destination); !os.IsNotExist(err) {
		t.Fatal("protected installation still exists")
	}
	sourceStat, err := os.Stat(recs[0].path)
	if err != nil || sourceStat.Mode().Perm()&0222 != 0 {
		t.Fatal("uninstall altered protected parser source")
	}
}
