package main

import (
	"bytes"
	"errors"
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
				if !strings.Contains(frame, "check base Compose") || !strings.Contains(frame, "cache-secondary · Parameters") {
					t.Fatalf("second apply did not detect the retained base changed:\n%s", frame)
				}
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
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.openRedis()
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("redis · Preview")

	cleanupErr := errors.New("could not remove project lock")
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
	frame := ui.waitFor("Review the project before applying again.")
	if !strings.Contains(frame, cleanupErr.Error()) || !strings.Contains(frame, "Presets · Built-in") {
		t.Fatalf("catalog did not show the partial apply:\n%s", frame)
	}
	ui.press(tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor(`entry "redis" already exists`)
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	select {
	case err := <-ui.done:
		if !errors.Is(err, cleanupErr) {
			t.Fatalf("exit error = %v, want %v", err, cleanupErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TUI did not exit")
	}
}
