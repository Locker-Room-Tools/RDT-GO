package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestServiceTUIRemoval(t *testing.T) {
	t.Chdir(t.TempDir())
	const base = "services:\n  app: {image: alpine, depends_on: [cache]}\n  cache: {image: redis:8}\n"
	const keep = "services:\n  api: {image: nginx}\n"
	const override = keep + "  cache: {image: redis:8-alpine, environment: {TOKEN: synthetic-marker}}\n"
	writeTUIFile(t, "compose.yaml", base)
	writeTUIFile(t, "compose.dev.yaml", override)
	writeTUIFile(t, "artifact.conf", "preserve me\n")

	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.press(tcell.KeyCtrlR)
	ui.waitFor("Entries in write target")
	ui.press(tcell.KeyF3)
	ui.waitFor("Base (optional)")
	ui.typeText("compose.dev.yaml")
	ui.press(tcell.KeyTab)
	ui.typeText("compose.yaml")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	frame := ui.waitFor(`"cache"`)
	if !strings.Contains(frame, `"api"`) || strings.Contains(frame, `"app"`) {
		t.Fatalf("picker should list entries in the override:\n%s", frame)
	}

	ui.press(tcell.KeyDown, tcell.KeyEnter)
	frame = ui.waitFor("still declare depends_on")
	for _, want := range []string{
		`Remove "cache" · Preview`,
		`Service "cache" is present in the model`,
		`still declare depends_on for "cache": app.`,
		"--- a/compose.dev.yaml",
		"-[redacted]",
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("preview is missing %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "synthetic-marker") {
		t.Fatalf("preview exposed existing content:\n%s", frame)
	}
	ui.press(tcell.KeyEnter, tcell.KeyEscape)
	ui.waitFor("Entries in write target")
	checkTUIFile(t, "compose.dev.yaml", override)

	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("still declare depends_on")
	const changedBase = base + "  other: {image: alpine, depends_on: [cache]}\n"
	writeTUIFile(t, "compose.yaml", changedBase)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Build a new preview to retry.")
	checkTUIFile(t, "compose.dev.yaml", override)

	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor(`still declare depends_on for "cache": app, other.`)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor(`Removed "cache".`)
	checkTUIFile(t, "compose.dev.yaml", keep)
	checkTUIFile(t, "compose.yaml", changedBase)
	checkTUIFile(t, "artifact.conf", "preserve me\n")

	ui.press(tcell.KeyEnter)
	ui.waitFor(`No services still declare depends_on for "api".`)
	ui.press(tcell.KeyEscape)
	ui.waitFor("Entries in write target")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Presets · Built-in")
	ui.press(tcell.KeyEscape)
	ui.waitForExit()
}

func TestRunRemoveWithoutPrompt(t *testing.T) {
	t.Chdir(t.TempDir())
	const remaining = "services:\n  app: {image: alpine}\n"
	const original = remaining + "  cache: {image: redis:8}\n"
	writeTUIFile(t, "compose.yaml", original)

	var out bytes.Buffer
	if err := run([]string{"remove", "cache", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.HasPrefix(got, `Would remove the "cache" entry from "compose.yaml".`) || !strings.Contains(got, "--- a/compose.yaml") {
		t.Fatalf("unexpected CLI preview: %q", got)
	}
	checkTUIFile(t, "compose.yaml", original)

	out.Reset()
	if err := run([]string{"--json", "remove", "cache"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	const want = `{"schema_version":1,"ok":true,"result":{"status":"applied","project_dir":".","files":[{"path":"compose.yaml","action":"update"}],"service":"cache","scope":"compose","service_present":false,"dependents":[]}}` + "\n"
	if got := out.String(); got != want {
		t.Fatalf("JSON result = %q, want %q", got, want)
	}
	checkTUIFile(t, "compose.yaml", remaining)
}

func TestRemoveCleanupPreviewHint(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services:\n  app: {image: alpine}\n")
	writeTUIFile(t, "compose dev.yaml", "services:\n  app: {image: busybox}\n  cache: {image: redis:8}\n")

	const hint = "For manual cleanup review, run rdt compose cleanup-preview with one -f per project Compose file, in merge order."
	for _, test := range []struct {
		name    string
		service string
		flags   []string
		hint    bool
		fail    bool
	}{
		{name: "dry run", service: "cache", flags: []string{"--dry-run"}},
		{name: "service remains in base", service: "app"},
		{name: "missing service", service: "missing", fail: true},
		{name: "service absent after apply", service: "cache", hint: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"remove", test.service, "--base", "compose.yaml", "-f", "compose dev.yaml"}, test.flags...)
			var out bytes.Buffer
			if err := run(args, nil, &out); (err != nil) != test.fail {
				t.Fatalf("remove failed = %t, want %t (error: %v)", err != nil, test.fail, err)
			}
			if got := out.String(); strings.Contains(got, "rdt compose cleanup-preview") != test.hint ||
				test.hint && !strings.Contains(got, hint) {
				t.Fatalf("unexpected cleanup guidance: %q", got)
			}
		})
	}
}
