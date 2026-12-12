package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/add"
)

func TestServiceTUIStackOpenAndSwitchProfile(t *testing.T) {
	t.Chdir(t.TempDir())
	const source = `# preserve original
format_version: 2
presets:
  - {id: postgres, name: db, params: {port: 15432}}
profiles:
  demo: {db: {port: 25432}}
  test: {db: {port: 35432}}
`
	writeTUIFile(t, "bundle.yaml", source)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("so")
	ui.waitFor("Open bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Preview profile: Base settings")
	ui.typeText("P")
	ui.waitFor("Stack · Preview and apply profile")
	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("Preview profile: demo")
	ui.typeText("p")
	ui.waitFor("25432:5432")
	ui.press(tcell.KeyEscape, tcell.KeyEnter)
	ui.waitFor("Stack · postgres parameters")
	replaceStackText(ui, 2, "orders")
	saveStackEntry(ui, "1. orders (postgres)")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.typeText("copy.yaml")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "copy.yaml".`)
	checkTUIFile(t, "bundle.yaml", source)
	data, err := os.ReadFile("copy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, port := range map[string]int64{"": 15432, "demo": 25432, "test": 35432} {
		got, err := add.ParseBundleWithProfile(bytes.NewReader(data), name)
		if err != nil || len(got) != 1 || got[0].Name != "orders" || got[0].Overrides["port"] != port {
			t.Fatalf("%s: %v, %v", name, got, err)
		}
	}
	ui.typeText("P")
	ui.waitFor("Stack · Preview and apply profile")
	ui.press(tcell.KeyUp, tcell.KeyEnter)
	ui.waitFor("Preview profile: Base settings")
	ui.typeText("p")
	ui.waitFor("15432:5432")
	ui.press(tcell.KeyEscape)
	ui.typeText("P")
	ui.waitFor("Stack · Preview and apply profile")
	ui.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("Preview profile: test")
	ui.typeText("p")
	ui.waitFor("35432:5432")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied 1 preset.")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	output, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(output, []byte("35432:5432")) {
		t.Fatalf("apply selected profile: %s %v", output, err)
	}
}

func TestServiceTUIStackReplaceDraft(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "bundle.yaml", "format_version: 1\npresets: [{id: redis}]\n")
	writeTUIFile(t, "bad.yaml", strings.Repeat("x", 65537))
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("s")
	ui.waitFor("Stack builder")
	chooseStackPreset(ui, "postgres")
	saveStackEntry(ui, "1. postgres")
	ui.typeText("obad.yaml")
	ui.press(tcell.KeyEnter)
	ui.waitFor("bundle exceeds 64 KiB")
	ui.press(tcell.KeyEscape)
	ui.waitFor("1. postgres")
	for _, replace := range []bool{false, true} {
		ui.typeText("o")
		ui.waitFor("Open bundle YAML")
		ui.press(tcell.KeyEnter)
		ui.waitFor("Replace current draft?")
		if replace {
			ui.press(tcell.KeyDown, tcell.KeyEnter)
			ui.waitFor("1. redis")
		} else {
			ui.press(tcell.KeyEnter)
			ui.waitFor("1. postgres")
		}
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	checkNoTUIFiles(t)
}
