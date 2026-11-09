package gui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// Verify the shipped skin rather than a design mockup. These files are embedded
// directly into the Windows executable by the GUI server.
func TestMonochromeThemeHasNoColoredAccents(t *testing.T) {
	css, err := assets.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}

	colorPattern := regexp.MustCompile(`#[[:xdigit:]]{3,8}\b`)
	colors := colorPattern.FindAllString(string(css), -1)
	if len(colors) < 30 {
		t.Fatalf("theme appears incomplete: found only %d color declarations", len(colors))
	}
	for _, hex := range colors {
		value := strings.TrimPrefix(strings.ToLower(hex), "#")
		switch len(value) {
		case 3, 4:
			if value[0] != value[1] || value[1] != value[2] {
				t.Errorf("non-monochrome color: %s", hex)
			}
		case 6, 8:
			if value[0:2] != value[2:4] || value[2:4] != value[4:6] {
				t.Errorf("non-monochrome color: %s", hex)
			}
		default:
			t.Errorf("invalid hexadecimal color length: %s", hex)
		}
	}
}

func TestSplashAndReducedMotionContract(t *testing.T) {
	html, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	css, err := assets.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	markup, style, script := string(html), string(css), string(js)
	for _, assertion := range []struct{ what, text, expected string }{
		{"HTML", markup, `id="startupSplash"`},
		{"HTML", markup, `aria-live="polite"`},
		{"CSS", style, "@media (prefers-reduced-motion: reduce)"},
		{"CSS", style, ".splash.is-leaving"},
		{"CSS", style, ".progress-track.indeterminate"},
		{"JavaScript", script, `matchMedia("(prefers-reduced-motion: reduce)")`},
		{"JavaScript", script, `event.key === "Escape"`},
		{"JavaScript", script, `setTimeout(dismissSplash, remaining)`},
		{"JavaScript", script, "showWorkspace();"},
	} {
		if !strings.Contains(assertion.text, assertion.expected) {
			t.Error(fmt.Sprintf("%s missing %s", assertion.what, assertion.expected))
		}
	}
	if strings.Contains(markup, `id="skipSplash"`) || strings.Contains(markup, "跳过动画") {
		t.Fatal("the brief splash should not show a skip control")
	}
	if strings.Contains(style, "@import") || strings.Contains(style, "url(http") {
		t.Fatal("the visual shell must load offline and not depend on remote animation assets")
	}
	if strings.Contains(script, "style.background") {
		t.Fatal("task state colors must come from the monochrome theme, not injected inline styles")
	}
}

func TestExplorerShortcutsAndReadableTypography(t *testing.T) {
	html, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	css, err := assets.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`id="topOpenDir"`,
		`data-explorer-kind="game"`,
		`data-explorer-kind="library"`,
		`data-explorer-kind="output"`,
	} {
		if !strings.Contains(string(html), expected) {
			t.Errorf("missing root folder button %s", expected)
		}
	}
	for _, expected := range []string{
		`data-explorer-kind="demo"`,
		`data-explorer-kind="parsed"`,
		`data-explorer-kind="replay"`,
		`data-explorer-kind="legacy"`,
		`data-explorer-kind="voice"`,
		`await api("/api/explorer", "POST", request)`,
		"updateFolderButtons();",
	} {
		if !strings.Contains(string(js), expected) {
			t.Errorf("missing Explorer action contract %s", expected)
		}
	}
	style := string(css)
	if !strings.Contains(style, "body { font-size: 14px;") ||
		!strings.Contains(style, `"Segoe UI", "Microsoft YaHei UI"`) {
		t.Fatal("font clarity defaults regressed")
	}
	for _, motion := range []string{"@keyframes panel-in { from { opacity: 0; }"} {
		if !strings.Contains(style, motion) {
			t.Errorf("text-bearing animation regressed to scaled layers: %s", motion)
		}
	}
}

func TestNavigationKeepsPagesVisibleAndRecProtectionIsExposed(t *testing.T) {
	html, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	css, err := assets.ReadFile("assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	style, script := string(css), string(js)
	if strings.Contains(style, ".screen.screen-reveal") || strings.Contains(script, "revealScreen(") {
		t.Fatal("navigation must not fade the whole work area on every tab switch")
	}
	for _, contract := range []string{
		"demoViews: {",
		"cached.items !== null",
		"if (cache.items === null)",
		"if (!app.voicesRendered)",
		"if (!app.installedRendered)",
		"data-rec-scope=",
		"data-rec-readonly=",
		"api(\"/api/rec-protection\", \"POST\", req)",
	} {
		if !strings.Contains(script, contract) {
			t.Errorf("missing stable navigation/REC UI contract: %s", contract)
		}
	}
	if !strings.Contains(string(html), "data-rec-scope=\"all-parsed\"") {
		t.Error("settings page lost the all-parsed REC read-only controls")
	}
	if strings.Contains(style, ".voice-card:nth-child(2) { animation") ||
		strings.Contains(style, ".stat:nth-child(2) { animation") {
		t.Error("repeated card entrances cause the right side to blink again")
	}
}
