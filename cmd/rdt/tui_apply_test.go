package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/add"
)

func TestServiceTUIConsecutiveApplies(t *testing.T) {
	for _, base := range []string{"", "compose.yaml"} {
		name := "alternate target"
		if base != "" {
			name = "base and override"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			const baseContents = "services:\n  base-web:\n    image: nginx\n"
			writeTUIFile(t, "compose.yaml", baseContents)
			for _, id := range []string{"cache-primary", "cache-secondary"} {
				presetDir := filepath.Join("presets", id)
				if err := os.MkdirAll(presetDir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeTUIFile(t, filepath.Join(presetDir, "preset.yaml"), "format_version: 1\nid: "+id+`
compose: compose.tmpl
parameters:
  port: {type: integer, default: 8080}
`)
				writeTUIFile(t, filepath.Join(presetDir, "compose.tmpl"), "services:\n  "+id+`:
    image: nginx
    ports:
      - "{{ .Params.port }}:80"
`)
			}

			var output bytes.Buffer
			ui := startTUITestWithOutput(t, &output, 160, 35)
			ui.waitFor("Presets · Built-in")
			ui.press(tcell.KeyCtrlO)
			ui.waitFor("Catalog directory")
			ui.typeText("presets")
			ui.press(tcell.KeyEnter)
			ui.waitFor("Presets · presets")
			ui.typeText("/CACHE")
			ui.waitFor("Search ID: CACHE")
			ui.press(tcell.KeyEnter)
			ui.waitFor("cache-primary · Parameters")
			ui.press(tcell.KeyEnd, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2, tcell.KeyBackspace2)
			ui.typeText("8181")
			ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
			ui.waitFor("Base (optional)")
			const target = "compose.dev.yaml"
			ui.typeText(target)
			ui.press(tcell.KeyTab)
			ui.typeText(base)
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			ui.waitFor("cache-primary · Parameters")
			ui.press(tcell.KeyBacktab, tcell.KeyEnter)
			ui.waitFor("8181:80")
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			path := filepath.Join(dir, target)
			frame := ui.waitFor("Applied cache-primary.")
			for _, fragment := range []string{"Presets · presets", "Search ID: CACHE", "Compose: " + path} {
				if !strings.Contains(frame, fragment) {
					t.Fatalf("catalog did not show %q after apply:\n%s", fragment, frame)
				}
			}

			ui.press(tcell.KeyDown, tcell.KeyEnter)
			ui.waitFor("cache-secondary · Parameters")
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			frame = ui.waitFor("8080:80")
			if !strings.Contains(frame, "--- a/"+target) || !strings.Contains(frame, "cache-secondary:") {
				t.Fatalf("second preview did not plan an update to %s:\n%s", target, frame)
			}

			if base != "" {
				const changedBase = "services:\n  base-web:\n    image: nginx\n  cache-secondary:\n    image: nginx\n"
				writeTUIFile(t, base, changedBase)
				ui.press(tcell.KeyTab, tcell.KeyEnter)
				frame = ui.waitFor("Build a new preview to retry.")
				if !strings.Contains(frame, "check base Compose") || !strings.Contains(frame, "cache-secondary · Apply failed") {
					t.Fatalf("second apply did not detect the retained base changed:\n%s", frame)
				}
				ui.press(tcell.KeyEscape)
				ui.waitFor("cache-secondary · Parameters")
				ui.press(tcell.KeyEnter)
				ui.waitFor(`entry "cache-secondary" already exists`)
				writeTUIFile(t, base, baseContents)
				ui.press(tcell.KeyEnter)
				ui.waitFor("cache-secondary · Preview")
			}

			ui.press(tcell.KeyTab, tcell.KeyEnter)
			ui.waitFor("Applied cache-secondary.")
			ui.press(tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
			checkTUIFile(t, "compose.yaml", baseContents)
			contents, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range []string{"cache-primary:", "8181:80", "cache-secondary:", "8080:80"} {
				if !strings.Contains(string(contents), fragment) {
					t.Fatalf("%s is missing %q:\n%s", path, fragment, contents)
				}
			}
			if want := strings.Repeat("Applied changes to "+path+"\n", 2); output.String() != want {
				t.Fatalf("output = %q, want %q", output.String(), want)
			}
		})
	}
}

func TestServiceTUIPartialApplyReturnsToCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const target = "dev.yaml"
	writeTUIFile(t, target, "services: {}\n")
	var output bytes.Buffer
	ui := startTUITestWithOutput(t, &output, 30, 16)
	ui.waitFor("Presets · Built-in")
	ui.typeText("/REDIS")
	ui.waitFor("Search ID: REDIS")
	ui.press(tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("Compose files")
	ui.typeText(target)
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("+++ b/" + target)

	cleanupErr := fmt.Errorf("changes applied, but could not remove project lock: %w", &os.PathError{
		Op: "remove", Path: filepath.Join(dir, strings.Repeat("long-segment/", 20), ".rdt.lock"), Err: os.ErrPermission,
	})
	ui.app.QueueUpdate(func() {
		confirm := ui.service.confirm
		ui.service.confirm = func(apply bool) tuiResult {
			result := confirm(apply)
			if result.change.Status == add.Applied && result.err == nil {
				result.err = cleanupErr
			}
			return result
		}
	})
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	frame := ui.waitFor("redis · Partial apply")
	text := strings.Join(strings.Fields(frame), " ")
	for _, fragment := range []string{"Review the project before applying again.", "could not remove project lock:", "Esc Catalog"} {
		if !strings.Contains(text, fragment) {
			t.Fatalf("partial apply result did not show %q:\n%s", fragment, frame)
		}
	}
	ui.press(tcell.KeyEnd)
	if frame := ui.waitFor("denied"); !strings.Contains(strings.Join(strings.Fields(frame), " "), "permission denied") {
		t.Fatalf("partial apply result did not show the end of the error:\n%s", frame)
	}
	ui.press(tcell.KeyEscape)
	if frame := ui.waitFor("Presets · Built-in"); !strings.Contains(frame, "Search ID: REDIS") {
		t.Fatalf("catalog lost the search after partial apply:\n%s", frame)
	}
	ui.app.QueueUpdate(func() {
		if ui.service.loaded != nil || ui.service.confirm != nil {
			t.Error("partial apply retained the previous preset or preview")
		}
	})
	ui.press(tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor(`entry "redis" already exists`)
	ui.press(tcell.KeyEscape)
	ui.waitFor("Presets · Built-in")

	eventErr := tcell.NewEventError(errors.New("terminal event failed"))
	if err := ui.screen.PostEvent(eventErr); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ui.done:
		if !errors.Is(err, cleanupErr) || !errors.Is(err, eventErr) {
			t.Fatalf("exit error = %v, want both %v and %v", err, cleanupErr, eventErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TUI did not exit")
	}
	if want := "Applied changes to " + filepath.Join(dir, target) + "\n"; output.String() != want {
		t.Fatalf("output = %q, want %q", output.String(), want)
	}
}
