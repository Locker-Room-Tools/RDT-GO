package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestRunAddNetwork(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	const compose = "services: {}\nnetworks: {shared: {}, outside: {external: true, name: actual}}\n"
	writeTUIFile(t, path, compose)

	var out bytes.Buffer
	if err := run([]string{"add", "redis", "-f", path, "--list-networks"}, nil, &out); err != nil || out.String() != "outside\nshared\n" {
		t.Fatalf("unexpected network list %q, %v", &out, err)
	}
	out.Reset()
	if err := run([]string{"--json", "add", "redis", "-f", path, "--network", "outside", "--dry-run"}, nil, &out); err != nil ||
		!strings.Contains(out.String(), `"network":"outside"`) || !strings.Contains(out.String(), "networks: [outside]") {
		t.Fatalf("unexpected JSON preview %s, %v", &out, err)
	}
	checkTUIFile(t, path, compose)

	out.Reset()
	if err := run([]string{"add", "redis", "-f", path, "--network", "actual"}, nil, &out); err == nil ||
		!strings.Contains(err.Error(), `unknown Compose network "actual"`) || out.Len() != 0 {
		t.Fatalf("unexpected rejection %s, %v", &out, err)
	}
	checkTUIFile(t, path, compose)
}

func TestWizardNetworkSelection(t *testing.T) {
	for _, selection := range []string{"", "outside", "unknown"} {
		t.Run("network="+selection, func(t *testing.T) {
			dir := t.TempDir()
			base, target := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "override.yaml")
			const compose = "services: {}\nnetworks: {outside: {external: true}}\n"
			writeTUIFile(t, base, compose)
			var out bytes.Buffer
			input := strings.NewReader("\n\n\n" + selection + "\nyes\n")
			err := run([]string{"wizard", "redis", "-f", target, "--base", base}, input, &out)
			if !strings.Contains(out.String(), `Declared Compose networks ["outside"]`) {
				t.Fatalf("wizard did not offer the network: %s", &out)
			}
			checkTUIFile(t, base, compose)
			if selection == "unknown" {
				if err == nil || !strings.Contains(err.Error(), `unknown Compose network "unknown"`) || strings.Contains(out.String(), "Apply this plan?") {
					t.Fatalf("unexpected rejection %s, %v", &out, err)
				}
				if _, err := os.Stat(target); !os.IsNotExist(err) {
					t.Fatalf("rejected wizard wrote Compose: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			chosen := selection != ""
			if strings.Contains(out.String(), `Network "outside"`) != chosen || strings.Contains(string(data), "- outside") != chosen {
				t.Fatalf("wizard preview and apply disagree with %q: %s\n%s", selection, &out, data)
			}
		})
	}
}

func TestServiceTUINetworkSelectionUsesSelectedComposeFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {}\nnetworks: {unselected: {}}\n")
	const base = "services: {}\nnetworks: {backend: {}}\n"
	const override = "networks: {outside: {external: true}}\n"
	writeTUIFile(t, "base.yaml", base)
	writeTUIFile(t, "override.yaml", override)
	ui := startTUITestWithOutput(t, &bytes.Buffer{}, 160, 35)
	ui.waitFor("Presets · Built-in")
	ui.openRedis()
	ui.press(tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("Base (optional)")
	ui.typeText("override.yaml")
	ui.press(tcell.KeyTab)
	ui.typeText("base.yaml")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyEnter)
	frame := ui.waitFor("redis · Network")
	for _, expected := range []string{"Preset default", "backend", "outside"} {
		if !strings.Contains(frame, expected) {
			t.Fatalf("network picker is missing %q: %s", expected, frame)
		}
	}
	if strings.Contains(frame, "unselected") {
		t.Fatalf("network picker included a different project: %s", frame)
	}
	ui.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
	if frame := ui.waitFor("redis · Preview"); !strings.Contains(frame, `Network "outside"`) || !strings.Contains(frame, "- outside") {
		t.Fatalf("preview did not show the chosen attachment: %s", frame)
	}
	checkTUIFile(t, "override.yaml", override)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitForExit()
	checkTUIFile(t, "base.yaml", base)
	data, err := os.ReadFile("override.yaml")
	if err != nil || !strings.Contains(string(data), "- outside") || !strings.Contains(string(data), override) {
		t.Fatalf("apply did not preserve the declared network and attach Redis: %q, %v", data, err)
	}
}
