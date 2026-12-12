package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rdt/internal/preset"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestServiceTUIRedis(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	ui := startTUITest(t)
	target := "Compose: " + filepath.Join(dir, "compose.yaml")
	ui.waitFor(target)
	if frame := ui.openRedis(); !strings.Contains(frame, target) {
		t.Fatalf("form did not show %q", target)
	}
	ui.press(tcell.KeyTab, tcell.KeyTab)
	ui.typeText(" ")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	if frame := ui.waitFor("6379:6379"); !strings.Contains(frame, target) {
		t.Fatalf("preview did not show %q", target)
	}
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

	ui.press(tcell.KeyEscape)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyEnter)
	ui.waitFor("6381:6379")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied redis.")
	ui.press(tcell.KeyEscape)
	ui.waitForExit()
	got, err := os.ReadFile("compose.yaml")
	if err != nil || !strings.Contains(string(got), "# another editor\n") || !strings.Contains(string(got), "6381:6379") {
		t.Fatalf("expected the new port and the external edit, got %q (%v)", got, err)
	}
}

func TestServiceTUILocalPreset(t *testing.T) {
	t.Setenv("RDT_VIM_KEYS", "1")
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
	writeTUIFile(t, "base.yaml", "services: {}\nnetworks: {backend: {}}\n")

	const token = "secret-hjkl"
	openPreview := func(ui *tuiTestDriver) {
		ui.waitFor("Presets · Built-in")
		ui.press(tcell.KeyCtrlO)
		ui.waitFor("Catalog directory (blank for default catalogs)")
		ui.typeText("presets")
		ui.press(tcell.KeyEnter)
		ui.waitFor("Presets · presets")
		ui.press(tcell.KeyEnter)
		ui.waitFor("secret-web · Parameters")
		ui.press(tcell.KeyBacktab, tcell.KeyEnter)
		ui.waitFor("Base (optional)")
		ui.typeText("compose.yaml")
		ui.press(tcell.KeyTab)
		ui.typeText("base.yaml")
		ui.press(tcell.KeyTab, tcell.KeyEnter)
		ui.waitFor("secret-web · Parameters")
		ui.press(tcell.KeyTab, tcell.KeyTab)
		ui.typeText(token)
		frame := ui.waitFor(strings.Repeat("*", len(token)))
		if strings.Contains(frame, token) {
			t.Fatal("the form displayed the secret")
		}
		ui.press(tcell.KeyTab, tcell.KeyEnter)
		frame = ui.waitFor("token.txt")
		if !strings.Contains(frame, "secret-web · Preview") {
			t.Fatalf("expected to go straight to the preview: %s", frame)
		}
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
	ui.waitFor("Applied secret-web.")
	ui.press(tcell.KeyEscape)
	ui.waitForExit()
	checkTUIFile(t, "token.txt", token)
	got, err := os.ReadFile("compose.yaml")
	if err != nil || !strings.Contains(string(got), "8181:80") {
		t.Fatalf("expected Compose with the edited port, got %q (%v)", got, err)
	}
}

func TestServiceTUICatalogSearch(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	for _, id := range []string{"cache-primary", "cache-secondary", "other-local"} {
		dir := filepath.Join("presets", id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeTUIFile(t, filepath.Join(dir, "preset.yaml"), "format_version: 1\nid: "+id+"\ncompose: compose.tmpl\n")
		writeTUIFile(t, filepath.Join(dir, "compose.tmpl"), "services: {}\n")
	}

	ui := startTUITest(t)
	ui.waitFor("/ Search")
	ui.typeText("/AFKA")
	frame := ui.waitFor("Search ID: AFKA")
	if !strings.Contains(frame, "kafka-ui") || strings.Contains(frame, "caddy") {
		t.Fatalf("expected only matching built-in presets, got:\n%s", frame)
	}
	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("kafka-ui · Parameters")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Search ID: AFKA")
	ui.press(tcell.KeyEscape)
	if frame := ui.waitFor("/ Search"); !strings.Contains(frame, "caddy") {
		t.Fatalf("expected the full built-in catalog after Esc, got:\n%s", frame)
	}

	ui.press(tcell.KeyCtrlO)
	ui.waitFor("Catalog directory (blank for default catalogs)")
	ui.typeText("presets")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Presets · presets")
	ui.typeText("/ACHE")
	frame = ui.waitFor("Search ID: ACHE")
	if !strings.Contains(frame, "cache-primary") || !strings.Contains(frame, "cache-secondary") || strings.Contains(frame, "other-local") {
		t.Fatalf("expected only matching local presets, got:\n%s", frame)
	}
	ui.press(tcell.KeyDown, tcell.KeyUp, tcell.KeyEnter)
	ui.waitFor("cache-primary · Parameters")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Search ID: ACHE")
	ui.typeText("x")
	frame = ui.waitFor("No matching presets.")
	if strings.Contains(frame, "cache-primary") || strings.Contains(frame, "other-local") {
		t.Fatalf("expected an empty result list, got:\n%s", frame)
	}
	ui.press(tcell.KeyDown, tcell.KeyEnter, tcell.KeyBackspace2)
	if frame := ui.waitFor("cache-secondary"); strings.Contains(frame, "No matching presets.") {
		t.Fatalf("expected the empty state to clear when matches return, got:\n%s", frame)
	}
	ui.press(tcell.KeyEscape)
	if frame := ui.waitFor("/ Search"); !strings.Contains(frame, "other-local") || strings.Contains(frame, "Search ID:") {
		t.Fatalf("expected Esc to close search and restore the local catalog, got:\n%s", frame)
	}
	ui.press(tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIVimNavigation(t *testing.T) {
	ids, err := preset.List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, setting string
		index         int
	}{
		{name: "default"},
		{name: "enabled", setting: "1", index: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RDT_VIM_KEYS", tt.setting)
			t.Chdir(t.TempDir())
			ui := startTUITest(t)
			ui.waitFor("/ Search")
			ui.typeText("jjk")
			ui.press(tcell.KeyEnter)
			ui.waitFor(ids[tt.index] + " · Parameters")

			ui.press(tcell.KeyEscape)
			ui.waitFor("/ Search")
			ui.typeText("/hjkl")
			ui.waitFor("Search ID: hjkl")
			ui.press(tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
		})
	}
}

func TestServiceTUIVimScrolling(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		app := tview.NewApplication()
		ui := serviceTUI{app: app, vimKeys: enabled}
		ui.paths.Output = "compose.yaml"
		diff := newDiffView("text").ScrollToBeginning()
		ui.showWithTarget("Preview", "", diff, diff, func() {})
		press := func(key tcell.Key, ch rune) {
			focus := app.GetFocus()
			if event := app.GetInputCapture()(tcell.NewEventKey(key, ch, tcell.ModNone)); event != nil {
				focus.InputHandler()(event, nil)
			}
		}
		checkScroll := func(view *tview.TextView, key tcell.Key, ch rune, row, column int) {
			t.Helper()
			press(key, ch)
			if r, c := view.GetScrollOffset(); r != row || c != column {
				t.Fatalf("Vim enabled = %t, key = %v/%q, scroll = (%d, %d), want (%d, %d)", enabled, key, ch, r, c, row, column)
			}
		}
		// Arrow keys work in both modes. tview also receives the mapped keys.
		checkScroll(diff, tcell.KeyDown, 0, 1, 0)
		if enabled {
			checkScroll(diff, tcell.KeyRune, 'j', 2, 0)
			checkScroll(diff, tcell.KeyRune, 'k', 1, 0)
		} else {
			checkScroll(diff, tcell.KeyRune, 'j', 1, 0)
		}

		press(tcell.KeyF2, 0)
		path := app.GetFocus().(*tview.TextView).ScrollToBeginning()
		checkScroll(path, tcell.KeyRight, 0, 0, 1)
		if enabled {
			checkScroll(path, tcell.KeyRune, 'l', 0, 2)
			checkScroll(path, tcell.KeyRune, 'h', 0, 1)
		} else {
			checkScroll(path, tcell.KeyRune, 'l', 0, 1)
		}
	}
}

type tuiTestDriver struct {
	t       *testing.T
	app     *tview.Application
	service *serviceTUI
	screen  tcell.SimulationScreen
	frames  <-chan string
	done    <-chan error
}

func startTUITest(t *testing.T) *tuiTestDriver {
	t.Helper()
	return startTUITestWithOutput(t, io.Discard, 160, 35)
}

func startTUITestWithOutput(t *testing.T, output io.Writer, width, height int) *tuiTestDriver {
	t.Helper()
	skipHostPortProbes(t)
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication().SetScreen(screen)
	screen.SetSize(width, height)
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
	ui := &serviceTUI{app: app}
	go func() { done <- ui.run(output) }()
	t.Cleanup(app.Stop)
	return &tuiTestDriver{t: t, app: app, service: ui, screen: screen, frames: frames, done: done}
}

func skipHostPortProbes(t *testing.T) {
	t.Helper()
	// A nonlocal endpoint keeps Compose port conflict checks independent of Docker and local listeners.
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://example.invalid:2376")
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
