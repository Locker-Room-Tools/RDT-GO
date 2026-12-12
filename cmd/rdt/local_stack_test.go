package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func localStackProject(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "examples", "local-stack"))); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
}

func TestManagedLocalInstances(t *testing.T) {
	localStackProject(t)
	var out bytes.Buffer
	show := []string{"preset", "show", "cache-check", "--preset-dir", "presets"}
	if err := run(show, nil, &out); err != nil || !strings.Contains(out.String(), "server_port=<listener>") {
		t.Fatalf("local discovery: %s %v", out.String(), err)
	}
	for _, cmd := range [][]string{{"validate"}, {"plan"}, {"apply"}, {"verify"}, {"plan", "--check"}} {
		args := []string{"bundle", cmd[0], "stack.yaml", "--preset-dir", "presets", "--profile", "local"}
		args = append(args, cmd[1:]...)
		if response, err := callJSON(t, args...); err != nil {
			t.Fatalf("%v: %v %+v", args, err, response.Error)
		}
	}
	data, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		`"orders", "-p", "6380"`, `"redis-server", "--port", "6379"`,
		"orders-data:/data", "sessions-data:/data", "condition: service_healthy",
	} {
		if !bytes.Contains(data, []byte(part)) {
			t.Errorf("missing %s in %s", part, data)
		}
	}
	if err := os.CopyFS("elsewhere", os.DirFS("presets")); err != nil {
		t.Fatal(err)
	}
	if _, err := callJSON(t, "bundle", "apply", "stack.yaml", "--profile", "local", "--update", "--preset-dir", "elsewhere"); err == nil {
		t.Fatal("different catalog acquired the managed stack")
	}
	checkTUIFile(t, "compose.yaml", string(data))
}

func TestServiceTUILocalNamedStack(t *testing.T) {
	localStackProject(t)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.press(tcell.KeyCtrlO)
	ui.waitFor("Catalog directory")
	ui.typeText("presets")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Presets · presets")
	ui.typeText("sn")
	ui.waitFor("Stack builder · v2")
	chooseStackPreset(ui, "redis")
	saveStackEntry(ui, "1. redis (redis)")
	ui.typeText("r")
	ui.waitFor("cache-check for redis")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · cache-check parameters")
	saveStackEntry(ui, "2. cache-check (cache-check)")
	ui.typeText("g")
	ui.waitFor("host → redis (redis)")
	ui.press(tcell.KeyEscape)
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "bundle.yaml".`)
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	draft, err := readStackDraft("bundle.yaml", "presets")
	if err != nil || len(draft.requests) != 2 || draft.requests[1].References["host"] != "redis" || len(draft.requests[1].Overrides) != 0 {
		t.Fatalf("local draft: %+v %v", draft, err)
	}
}
