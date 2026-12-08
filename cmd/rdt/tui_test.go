package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/preset"
)

func TestServiceTUIRedis(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	ui := startTUITest(t)
	ui.waitFor("Compose: " + filepath.Join(dir, "compose.yaml"))

	ids, err := preset.List("")
	if err != nil {
		t.Fatal(err)
	}
	redis := slices.Index(ids, "redis")
	if redis < 0 {
		t.Fatal("Redis is missing from the catalog")
	}
	ui.press(slices.Repeat([]tcell.Key{tcell.KeyDown}, redis)...)
	ui.press(tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyTab, tcell.KeyTab)
	ui.typeText(" ")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("6379:6379")
	checkTUIFile(t, "compose.yaml", "services: {}\n")

	ui.press(tcell.KeyEscape)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnd)
	ui.press(tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2)
	ui.typeText("6381")
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("6381:6379")
	checkTUIFile(t, "compose.yaml", "services: {}\n")

	const external = "# another editor\nservices: {}\n"
	writeTUIFile(t, "compose.yaml", external)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	if frame := ui.waitFor("Build a new preview to retry."); !strings.Contains(frame, "changed while preparing the update") {
		t.Fatal("expected a Compose conflict")
	}
	checkTUIFile(t, "compose.yaml", external)

	ui.press(tcell.KeyEnter)
	ui.waitFor("6381:6379")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitForExit()
	got, err := os.ReadFile("compose.yaml")
	if err != nil || !strings.Contains(string(got), "# another editor\n") || !strings.Contains(string(got), "6381:6379") {
		t.Fatalf("expected the new port and the external edit, got %q (%v)", got, err)
	}
}

func TestServiceTUILocalPreset(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll("presets/secret-web", 0o700); err != nil {
		t.Fatal(err)
	}
	writeTUIFile(t, "presets/secret-web/preset.yaml", `format_version: 1
id: secret-web
compose: compose.tmpl
parameters:
  port: {type: integer, default: 8080, min: 1, max: 65535}
  token: {type: string, required: true, secret: true}
files:
  config: {source: token.tmpl, path: token.txt}
`)
	writeTUIFile(t, "presets/secret-web/compose.tmpl", `services:
  local-web:
    image: nginx
    ports:
      - "{{ .Params.port }}:80"
`)
	writeTUIFile(t, "presets/secret-web/token.tmpl", "{{ .Params.token }}")

	const token = "secret-hjkl"
	openPreview := func(ui *tuiTestDriver) {
		ui.waitFor("Presets · Built-in")
		ui.press(tcell.KeyCtrlO)
		ui.waitFor("Catalog directory (blank for built-in presets)")
		ui.typeText("presets")
		ui.press(tcell.KeyEnter)
		ui.waitFor("Presets · presets")
		ui.press(tcell.KeyEnter)
		ui.waitFor("secret-web · Parameters")
		ui.press(tcell.KeyTab)
		ui.typeText(token)
		frame := ui.waitFor(strings.Repeat("*", len(token)))
		if strings.Contains(frame, token) {
			t.Fatal("the form displayed the secret")
		}
		ui.press(tcell.KeyTab, tcell.KeyEnter)
		frame = ui.waitFor("token.txt")
		if strings.Contains(frame, token) || !strings.Contains(frame, "+[redacted]") {
			t.Fatal("the preview did not redact generated contents")
		}
		checkNoTUIFiles(t)
	}

	ui := startTUITest(t)
	openPreview(ui)
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	checkNoTUIFiles(t)

	ui = startTUITest(t)
	openPreview(ui)
	ui.press(tcell.KeyCtrlC)
	ui.waitForExit()
	checkNoTUIFiles(t)

	ui = startTUITest(t)
	openPreview(ui)
	ui.press(tcell.KeyEscape)
	ui.waitFor("secret-web · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnd)
	ui.press(tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2)
	ui.typeText("8181")
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("secret-web · Preview")
	checkNoTUIFiles(t)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitForExit()
	checkTUIFile(t, "token.txt", token)
	got, err := os.ReadFile("compose.yaml")
	if err != nil || !strings.Contains(string(got), "8181:80") {
		t.Fatalf("expected Compose with the edited port, got %q (%v)", got, err)
	}
}

func TestDiffView(t *testing.T) {
	lines := []struct {
		text  string
		color tcell.Color
	}{
		{"--- a/[blue].yaml", tcell.ColorAqua},
		{"+++ b/[blue].yaml", tcell.ColorAqua},
		{},
		{"@@ -1,3 +1,2 @@", tcell.ColorYellow},
		{" [red] context", tview.Styles.PrimaryTextColor},
		{"-[redacted]", tcell.ColorRed},
		{"--- removed content", tcell.ColorRed},
		{`+++ added [red][-]["region"][blue[] [:::https://example.com/a[b]]`, tcell.ColorLime},
		{`\ No newline at end of file`, tview.Styles.PrimaryTextColor},
		{"--- /dev/null", tcell.ColorAqua},
		{"+++ b/config.yaml", tcell.ColorAqua},
		{},
		{"@@ -0,0 +1,1 @@", tcell.ColorYellow},
		{"+last line", tcell.ColorLime},
	}
	var diff strings.Builder
	for _, line := range lines {
		diff.WriteString(line.text)
		diff.WriteByte('\n')
	}
	view := newDiffView(diff.String())
	if got := view.GetText(true); got != diff.String() {
		t.Fatalf("preview text = %q, want %q", got, diff.String())
	}

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	const width = 100
	screen.SetSize(width, len(lines))
	view.SetRect(0, 0, width, len(lines))
	view.Draw(screen)
	for y, line := range lines {
		for x, want := range line.text {
			got, style, _ := screen.Get(x, y)
			color, _, _ := style.Decompose()
			if got != string(want) || color != line.color {
				t.Fatalf("cell (%d, %d) = %q (%v), want %q (%v)", x, y, got, color, want, line.color)
			}
		}
	}

	view.SetRect(0, 0, width, 3)
	view.InputHandler()(tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone), nil)
	view.Draw(screen)
	got, style, _ := screen.Get(0, 1)
	color, _, _ := style.Decompose()
	if got != "+" || color != tcell.ColorLime {
		t.Fatalf("expected the styled last line after scrolling, got %q (%v)", got, color)
	}
}

type tuiTestDriver struct {
	t      *testing.T
	app    *tview.Application
	frames <-chan string
	done   <-chan error
}

func startTUITest(t *testing.T) *tuiTestDriver {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication().SetScreen(screen)
	screen.SetSize(120, 35)
	frames := make(chan string, 1)
	app.SetAfterDrawFunc(func(screen tcell.Screen) {
		var frame strings.Builder
		width, height := screen.Size()
		for y := range height {
			for x := range width {
				cell, _, _ := screen.Get(x, y)
				frame.WriteString(cell)
			}
			frame.WriteByte('\n')
		}
		select {
		case <-frames:
		default:
		}
		frames <- frame.String()
	})
	done := make(chan error, 1)
	go func() { done <- (&serviceTUI{app: app}).run(io.Discard) }()
	t.Cleanup(app.Stop)
	return &tuiTestDriver{t: t, app: app, frames: frames, done: done}
}

func (d *tuiTestDriver) press(keys ...tcell.Key) {
	for _, key := range keys {
		d.app.QueueEvent(tcell.NewEventKey(key, 0, tcell.ModNone))
	}
}

func (d *tuiTestDriver) typeText(value string) {
	for _, r := range value {
		d.app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func (d *tuiTestDriver) waitFor(fragment string) string {
	d.t.Helper()
	timeout := time.After(5 * time.Second)
	var last string
	for {
		select {
		case frame := <-d.frames:
			if strings.Contains(frame, fragment) {
				return frame
			}
			last = frame
		case err := <-d.done:
			d.t.Fatalf("TUI exited while waiting for %q: %v", fragment, err)
		case <-timeout:
			d.t.Fatalf("TUI never displayed %q. Last screen:\n%s", fragment, last)
		}
	}
}

func (d *tuiTestDriver) waitForExit() {
	d.t.Helper()
	select {
	case err := <-d.done:
		if err != nil {
			d.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		d.t.Fatal("TUI did not exit")
	}
}

func writeTUIFile(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkTUIFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q (%v), want %q", path, got, err, want)
	}
}

func checkNoTUIFiles(t *testing.T) {
	t.Helper()
	for _, name := range []string{"compose.yaml", "token.txt", ".rdt-add.lock"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be absent, stat returned %v", name, err)
		}
	}
}
