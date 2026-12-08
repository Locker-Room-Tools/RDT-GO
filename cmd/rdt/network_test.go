package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"go.yaml.in/yaml/v3"
)

const unusualNetworkKey = "row\nnext\x1b"
const unusualNetworkLabel = `"row\nnext\x1b"`
const unusualNetworkCompose = `services: {}
networks:
  " padded ": {external: true, name: actual}
  outside: {external: true, name: actual}
  "row\nnext\e": {external: true, name: actual}
  'row\nnext\x1b': {external: true, name: actual}
`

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

func TestListUnusualNetworks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compose.yaml")
	writeTUIFile(t, path, unusualNetworkCompose)
	args := []string{"add", "redis", "-f", path, "--list-networks"}
	var out bytes.Buffer
	wantText := "\" padded \"\noutside\n" + unusualNetworkLabel + "\n\"row\\\\nnext\\\\x1b\"\n"
	if err := run(args, nil, &out); err != nil || out.String() != wantText {
		t.Fatalf("unexpected network list %q, %v", &out, err)
	}

	out.Reset()
	if err := run(append([]string{"--json"}, args...), nil, &out); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result networkListResult
	}
	wantKeys := []string{" padded ", "outside", unusualNetworkKey, `row\nnext\x1b`}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || !slices.Equal(response.Result.Networks, wantKeys) {
		t.Fatalf("unexpected JSON networks %q, %v", response.Result.Networks, err)
	}
	checkTUIFile(t, path, unusualNetworkCompose)
}

func TestWizardNetworkSelection(t *testing.T) {
	for _, selection := range []string{"", "outside", "unknown"} {
		t.Run("network="+selection, func(t *testing.T) {
			dir := t.TempDir()
			base, target := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "override.yaml")
			const compose = "services: {}\nnetworks: {outside: {external: true}}\n"
			writeTUIFile(t, base, compose)
			var out bytes.Buffer
			input := strings.NewReader("\n\n\n" + selection + "\n\nyes\n")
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

func TestWizardUnusualNetworkSelection(t *testing.T) {
	for _, selection := range []struct {
		label, input, key string
	}{
		{"quoted", unusualNetworkLabel, unusualNetworkKey},
		{"padded raw", " padded ", " padded "},
	} {
		t.Run(selection.label, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			writeTUIFile(t, path, unusualNetworkCompose)
			var out bytes.Buffer
			input := strings.NewReader("\n\n\n" + selection.input + "\n\nyes\n")
			if err := run([]string{"wizard", "redis", "-f", path}, input, &out); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), unusualNetworkLabel) {
				t.Fatalf("wizard did not offer the quoted network: %s", &out)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var compose struct {
				Services map[string]struct{ Networks []string }
			}
			if err := yaml.Unmarshal(data, &compose); err != nil {
				t.Fatal(err)
			}
			if got := compose.Services["redis"].Networks; !slices.Equal(got, []string{selection.key}) {
				t.Fatalf("Redis networks = %q, want %q", got, selection.key)
			}
		})
	}
}

func TestServiceTUINetworkSelectionUsesSelectedComposeFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	const unselected = "services: {}\nnetworks: {unselected: {}}\n"
	writeTUIFile(t, "compose.yaml", unselected)
	const base = "services: {}\nnetworks: {backend: {}, \"Preset default\": {external: true, name: actual}}\n"
	const override = "networks: {outside: {external: true}, \"row\\nnext\\e\": {external: true, name: actual}}\n"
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
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	frame := ui.waitFor("redis · Network")
	for _, expected := range []string{"Preset default", `"Preset default"`, "backend", "outside", unusualNetworkLabel} {
		if !strings.Contains(frame, expected) {
			t.Fatalf("network picker is missing %q: %s", expected, frame)
		}
	}
	if strings.Contains(frame, "unselected") {
		t.Fatalf("network picker included a different project: %s", frame)
	}
	if strings.Contains(frame, `"backend"`) {
		t.Fatalf("network picker quoted an ordinary name: %s", frame)
	}
	ui.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
	if frame := ui.waitFor("redis · Preview"); !strings.Contains(frame, `Network "outside"`) || !strings.Contains(frame, "- outside") {
		t.Fatalf("preview did not show the chosen attachment: %s", frame)
	}
	checkTUIFile(t, "override.yaml", override)
	ui.press(tcell.KeyEscape)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Presets · Built-in")
	ui.press(tcell.KeyEscape)
	ui.waitForExit()
	checkTUIFile(t, "compose.yaml", unselected)
	checkTUIFile(t, "base.yaml", base)
	checkTUIFile(t, "override.yaml", override)
}
