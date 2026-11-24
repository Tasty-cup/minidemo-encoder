package demomanager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeManagerDirs(t *testing.T) (*Config, string, string, string) {
	t.Helper()
	rawRoot := t.TempDir()
	root := rawRoot
	if real, err := filepath.EvalSymlinks(rawRoot); err == nil {
		root = real
	}
	gameParent := filepath.Join(root, "Counter-Strike Global Offensive")
	game := filepath.Join(gameParent, "csgo")
	library := filepath.Join(root, "Demo 素材")
	for _, dir := range []string{game, library, filepath.Join(game, "replays"), filepath.Join(library, "比赛", "map1")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	c := DefaultConfig(root)
	if err := c.SetGameDir(gameParent); err != nil {
		t.Fatal(err)
	}
	if c.GameDir != game {
		t.Fatalf("CSGO game parent should resolve to csgo: got %s, want %s", c.GameDir, game)
	}
	if err := c.SetLibraryDir(library); err != nil {
		t.Fatal(err)
	}
	return c, filepath.Join(root, "settings", "manager.json"), game, library
}

func makeDemo(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestManagerInstallReloadUninstallWithoutTouchingLibrary(t *testing.T) {
	c, configFile, game, library := makeManagerDirs(t)
	original := filepath.Join(library, "比赛", "map1", "带中文.dem")
	makeDemo(t, original, "HL2DEMO\x00example-data")
	originalInfo, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	c.VoiceScans[pathKey(original)] = VoiceScan{
		Size: originalInfo.Size(), ModifiedNS: originalInfo.ModTime().UnixNano(), Packets: 718,
	}
	untracked := filepath.Join(game, "original.dem")
	makeDemo(t, untracked, "the user's old demo")
	dest, err := c.InstallDemo(original, configFile)
	if err != nil {
		t.Fatal(err)
	}
	if dest != filepath.Join(game, "带中文.dem") {
		t.Fatalf("wrong destination %q", dest)
	}
	installedInfo, err := os.Stat(dest)
	if err != nil || !strings.Contains(c.ScanStatus(dest, installedInfo), "718包") {
		t.Fatalf("voice evidence was not carried over to installed copy: %v", err)
	}
	if _, err := c.InstallDemo(original, configFile); err == nil {
		t.Fatal("install must never overwrite existing game demo")
	}
	reloaded, err := Load(configFile, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.GameDir != game || reloaded.LibraryDir != library || len(reloaded.ManagedInstalls()) != 1 {
		t.Fatalf("manager settings not persisted: %+v", reloaded)
	}
	if !strings.Contains(reloaded.ScanStatus(dest, installedInfo), "718包") {
		t.Fatal("voice scan was not persisted for installed copy")
	}
	if err := reloaded.UninstallDemo(untracked, configFile); err == nil {
		t.Fatal("unmanaged original demo must not be deleted")
	}
	if _, err := os.Stat(untracked); err != nil {
		t.Fatal("unmanaged original demo removed")
	}
	if err := os.WriteFile(dest, []byte("changed demo!"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.UninstallDemo(dest, configFile); err == nil {
		t.Fatal("tampered installed demo must not be deleted")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal("modified demo unexpectedly removed")
	}
	if err := os.WriteFile(dest, []byte("HL2DEMO\x00example-data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.UninstallDemo(dest, configFile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("managed game demo still exists: %v", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("original library copy was removed: %v", err)
	}
	if _, err := os.Stat(untracked); err != nil {
		t.Fatal("unmanaged game demo should remain")
	}
	latest, err := Load(configFile, t.TempDir())
	if err != nil || len(latest.ManagedInstalls()) != 0 {
		t.Fatalf("uninstall record was not updated: %+v %v", latest, err)
	}
}

func TestManagerRejectsExternalSourcesAndOverlappingFolders(t *testing.T) {
	c, conf, game, lib := makeManagerDirs(t)
	outside := filepath.Join(filepath.Dir(lib), "outside.dem")
	makeDemo(t, outside, "HL2DEMO\x00xxx")
	if _, err := c.InstallDemo(outside, conf); err == nil {
		t.Fatal("outside-library demo accepted")
	}
	if err := c.SetLibraryDir(game); err == nil {
		t.Fatal("overlapping library and game allowed")
	}
	if err := c.SetGameDir(lib); err == nil {
		t.Fatal("overlapping game and library allowed")
	}
	if err := c.SetGameDir(filepath.Join(game, "not-exist")); err == nil {
		t.Fatal("missing game directory allowed")
	}
}

func TestManagerListsLibrarySubfoldersAndGameReplays(t *testing.T) {
	c, _, game, lib := makeManagerDirs(t)
	makeDemo(t, filepath.Join(lib, "比赛", "map1", "比赛1.DEM"), "sample")
	makeDemo(t, filepath.Join(lib, "root.dem"), "sample")
	makeDemo(t, filepath.Join(game, "replays", "download.dem"), "sample")
	makeDemo(t, filepath.Join(game, "view.dem"), "sample")
	makeDemo(t, filepath.Join(game, "anything.txt"), "ignore")
	demos, err := c.LibraryDemos()
	if err != nil || len(demos) != 2 {
		t.Fatalf("library list wrong: %+v %v", demos, err)
	}
	gameDemos, err := c.GameDemos()
	if err != nil || len(gameDemos) != 2 {
		t.Fatalf("game list wrong: %+v %v", gameDemos, err)
	}
	var replayFound bool
	for _, item := range gameDemos {
		if strings.Contains(item.Relative, "replays") {
			replayFound = true
		}
	}
	if !replayFound {
		t.Fatal("replays directory was not included")
	}
}

func TestManagerImportsGameDemosWithoutChangingOriginal(t *testing.T) {
	c, _, game, lib := makeManagerDirs(t)
	source := filepath.Join(game, "replays", "match.dem")
	makeDemo(t, source, "HL2DEMO\x00original")
	imported, err := c.ImportGameDemo(source)
	if err != nil {
		t.Fatal(err)
	}
	if imported != filepath.Join(lib, "match.dem") {
		t.Fatalf("wrong import %s", imported)
	}
	if _, err := c.ImportGameDemo(source); err == nil {
		t.Fatal("second import should refuse overwrite")
	}
	original, err := os.ReadFile(source)
	if err != nil || string(original) != "HL2DEMO\x00original" {
		t.Fatal("game original altered")
	}
}

func TestScanStatusOnlyTrustsMatchingFileMetadata(t *testing.T) {
	c, cfgPath, _, lib := makeManagerDirs(t)
	source := filepath.Join(lib, "x.dem")
	makeDemo(t, source, "PBDEMS2")
	s, err := c.ScanVoice(source)
	if err == nil || s.Error == "" {
		t.Fatal("unsupported CS2 demo must be classified as scan error, not no voice")
	}
	stat, _ := os.Stat(source)
	if got := c.ScanStatus(source, stat); got != "检查失败" {
		t.Fatalf("cached probe result wrong: %q", got)
	}
	if err := c.Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(cfgPath, filepath.Dir(cfgPath))
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.ScanStatus(source, stat); got != "检查失败" {
		t.Fatalf("scan cache was not persisted: %q", got)
	}
	makeDemo(t, source, "PBDEMS2 with new content")
	stat, _ = os.Stat(source)
	if got := reloaded.ScanStatus(source, stat); got != "未检查" {
		t.Fatalf("cache should invalidate on changed file: %q", got)
	}
}

func TestExportedVoiceManifestRequiresExistingWav(t *testing.T) {
	c, _, _, _ := makeManagerDirs(t)
	dir := filepath.Join(c.OutputDir, "voice", "de_mirage", "match")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	m := map[string]interface{}{
		"demo": "match", "map": "de_mirage", "status": "wav_exported",
		"packet_count": 123, "turns": []int{1, 2},
		"audio_files": []string{"match.wav", "missing.wav", "../escape.wav"},
	}
	raw, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, "voice.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	wav := append([]byte("RIFF1234WAVE"), make([]byte, 48)...)
	if err := os.WriteFile(filepath.Join(dir, "match.wav"), wav, 0644); err != nil {
		t.Fatal(err)
	}
	out, err := c.ExportedVoices()
	if err != nil || len(out) != 1 || len(out[0].Files) != 1 || out[0].Packets != 123 || out[0].TurnCount != 2 {
		t.Fatalf("voice output wrong: %+v %v", out, err)
	}
	match := FindExportedVoice(out, DemoItem{Path: filepath.Join(t.TempDir(), "match.dem")})
	if len(match) != 1 {
		t.Fatal("matching voice demo not found")
	}
}

func TestManagerGamePathRejectsCS2(t *testing.T) {
	root := t.TempDir()
	cs2 := filepath.Join(root, "game", "csgo")
	if err := os.MkdirAll(cs2, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveGameDir(cs2); err == nil {
		t.Fatal("CS2 directory should be rejected")
	}
}

func TestScanCacheFormatsVoicePresence(t *testing.T) {
	c, _, _, lib := makeManagerDirs(t)
	demo := filepath.Join(lib, "valid.dem")
	makeDemo(t, demo, "some data")
	info, _ := os.Stat(demo)
	c.VoiceScans[pathKey(demo)] = VoiceScan{Size: info.Size(), ModifiedNS: info.ModTime().UnixNano(), Packets: 3, ScannedAt: time.Now().Format(time.RFC3339)}
	if got := c.ScanStatus(demo, info); !strings.Contains(got, "3包") {
		t.Fatalf("voice status wrong %s", got)
	}
	c.VoiceScans[pathKey(demo)] = VoiceScan{Size: info.Size(), ModifiedNS: info.ModTime().UnixNano()}
	if got := c.ScanStatus(demo, info); got != "无语音包" {
		t.Fatalf("no voice status wrong: %s", got)
	}
}

func TestPathKeyAndIsInsideResolveAliases(t *testing.T) {
	rawRoot := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(rawRoot)
	if err != nil {
		t.Fatal(err)
	}
	rawChild := filepath.Join(rawRoot, "sub", "missing.dem")
	realChild := filepath.Join(realRoot, "sub", "missing.dem")
	if err := os.MkdirAll(filepath.Dir(realChild), 0755); err != nil {
		t.Fatal(err)
	}
	if PathKey(rawChild) != PathKey(realChild) {
		t.Fatalf("alias key mismatch: %q vs %q", PathKey(rawChild), PathKey(realChild))
	}
	if !isInside(realRoot, rawChild) || !isInside(rawRoot, realChild) {
		t.Fatalf("containment failed across path aliases: root=%q child=%q", realRoot, rawChild)
	}
}
