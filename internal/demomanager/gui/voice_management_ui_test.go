package gui

import (
	"strings"
	"testing"
)

// The shipped Voice page must show both actions for index-only demos rather
// than hiding the entire workflow when no decoder/WAV is available.
func TestVoiceInstallUninstallControlsAreAlwaysPresent(t *testing.T) {
	html, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	markup, script := string(html), string(js)
	for _, expected := range []string{`id="voiceManagePlan"`, `id="voiceDemoSelect"`, `id="voiceDemoSearch"`, `id="voiceManagerSettings"`} {
		if !strings.Contains(markup, expected) {
			t.Errorf("voice management UI missing %s", expected)
		}
	}
	for _, expected := range []string{
		`function voiceModeControls(row, source, surface = "library")`,
		`>安装 ' + escapeHTML(mode) + ' 语音</button>`,
		`>卸载 ' + escapeHTML(mode) + ' 语音</button>`,
		`voiceModeControls(row, voice, "voice")`,
		`voiceModeControls(row, voice)`,
		`data-voice-action`, `voice-adopt`,
		`需要先生成 split-full 分人 WAV`,
	} {
		if !strings.Contains(script, expected) {
			t.Errorf("voice actions hidden or missing %s", expected)
		}
	}
}
