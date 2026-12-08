package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/preset"
)

func TestServiceTUIComposeTargets(t *testing.T) {
	const base = "# project base\nservices:\n  web:\n    image: nginx\n"
	for _, tc := range []struct {
		name, output, base, wantError string
	}{
		{name: "alternate target", output: "sub/compose.dev.yaml"},
		{name: "base and override", output: "compose.dev.yaml", base: "compose.yaml"},
		{name: "implicit override", base: "compose.yaml", wantError: "explicit override path"},
		{name: "aliased base", output: "./compose.yaml", base: "compose.yaml", wantError: "distinct Compose files"},
		{name: "directory as output", output: "sub", wantError: "expected a regular file"},
		{name: "missing base", output: "compose.dev.yaml", base: "missing.yaml", wantError: "does not exist"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			writeTUIFile(t, "compose.yaml", base)
			if err := os.Mkdir("sub", 0o700); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			ui := startTUITestWithOutput(t, &output, 160, 35)
			ui.waitFor("Presets · Built-in")
			ui.openRedis()
			ui.press(tcell.KeyBacktab, tcell.KeyEnter)
			ui.waitFor("Base (optional)")
			ui.typeText(tc.output)
			ui.press(tcell.KeyTab)
			ui.typeText(tc.base)
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			if tc.output != "" {
				target := "Compose: " + filepath.Join(dir, tc.output)
				if frame := ui.waitFor("redis · Parameters"); !strings.Contains(frame, target) {
					t.Fatalf("form did not show %q", target)
				}
				ui.press(tcell.KeyBacktab, tcell.KeyEnter)
			}
			if tc.wantError != "" {
				if frame := ui.waitFor(tc.wantError); strings.Contains(frame, "redis · Preview") {
					t.Fatal("invalid paths reached preview")
				}
				if tc.output == "" {
					ui.press(tcell.KeyEscape)
				}
				ui.press(tcell.KeyEscape, tcell.KeyEscape)
				ui.waitForExit()
				checkTUIFile(t, "compose.yaml", base)
				return
			}

			path := filepath.Join(dir, tc.output)
			if frame := ui.waitFor("redis · Preview"); !strings.Contains(frame, "Compose: "+path) {
				t.Fatalf("preview did not show %q", path)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("expected target to be absent before apply, stat returned %v", err)
			}
			wantBase := base
			if tc.base != "" {
				wantBase = "# changed after preview\n" + base
				writeTUIFile(t, tc.base, wantBase)
				ui.press(tcell.KeyTab, tcell.KeyEnter)
				if frame := ui.waitFor("Build a new preview to retry."); !strings.Contains(frame, "check base Compose") {
					t.Fatal("expected the base change to invalidate the preview")
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("expected rejected apply to leave target absent, stat returned %v", err)
				}
				ui.press(tcell.KeyEnter)
				ui.waitFor("redis · Preview")
			}
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			ui.waitForExit()
			if got := output.String(); got != "Applied changes to "+path+"\n" {
				t.Fatalf("unexpected result %q", got)
			}
			checkTUIFile(t, "compose.yaml", wantBase)
			got, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(got), "  redis:\n") || strings.Contains(string(got), "  web:\n") {
				t.Fatalf("expected only the added service in %s, got %q (%v)", path, got, err)
			}
		})
	}
}

func TestServiceTUIInspectLongComposeTarget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("a", 160), "[red]"+strings.Repeat("b", 160))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	target, err := filepath.Abs("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	ui := startTUITestWithOutput(t, &output, 80, 24)
	inspect := func(screen string) {
		t.Helper()
		ui.press(tcell.KeyF2)
		lines := strings.Split(ui.waitFor("Compose target"), "\n")
		var path strings.Builder
		for _, line := range lines[1:23] {
			path.WriteString(strings.TrimRight(line, " "))
		}
		if path.String() != target {
			t.Fatalf("%s target = %q, want %q", screen, path.String(), target)
		}
		ui.press(tcell.KeyEnter, tcell.KeyTab, tcell.KeyEscape)
		if frame := ui.waitFor(screen); !strings.Contains(frame, "F2 Target") {
			t.Fatalf("%s did not advertise F2", screen)
		}
	}

	ui.waitFor("Presets · Built-in")
	ui.openRedis()
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab)
	inspect("redis · Parameters")
	ui.press(tcell.KeyEnter)
	ui.waitFor("redis · Preview")
	ui.press(tcell.KeyTab)
	inspect("redis · Preview")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected target to be absent before apply, stat returned %v", err)
	}
	ui.press(tcell.KeyEnter)
	ui.waitForExit()
	if got := output.String(); got != "Applied changes to "+target+"\n" {
		t.Fatalf("unexpected result %q", got)
	}
}

func (d *tuiTestDriver) openRedis() string {
	d.t.Helper()
	ids, err := preset.List("")
	if err != nil {
		d.t.Fatal(err)
	}
	redis := slices.Index(ids, "redis")
	if redis < 0 {
		d.t.Fatal("Redis is missing from the catalog")
	}
	d.press(slices.Repeat([]tcell.Key{tcell.KeyDown}, redis)...)
	d.press(tcell.KeyEnter)
	return d.waitFor("redis · Parameters")
}
