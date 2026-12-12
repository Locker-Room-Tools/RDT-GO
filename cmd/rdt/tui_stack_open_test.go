package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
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

func TestServiceTUIStackCompanions(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("sn")
	ui.waitFor("Stack builder · v2")
	chooseStackPreset(ui, "postgres")
	replaceStackText(ui, len("postgres"), "orders")
	saveStackEntry(ui, "1. orders (postgres)")
	ui.typeText("r")
	ui.waitFor("pgadmin for orders")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · pgadmin parameters")
	ui.press(tcell.KeyEscape)
	if frame := ui.waitFor("Stack builder · v2"); strings.Contains(frame, "pgadmin") {
		t.Fatal("cancelling inserted the companion")
	}
	chooseStackPreset(ui, "pgadmin")
	saveStackEntry(ui, "2. pgadmin (pgadmin)")
	ui.typeText("g")
	ui.waitFor("db_host → orders (postgres)")
	ui.press(tcell.KeyEscape)
	ui.typeText("r")
	ui.waitFor("No additional companions")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · pgadmin parameters")
	ui.press(tcell.KeyTab)
	replaceStackText(ui, len("orders"), "")
	saveStackEntry(ui, "2. pgadmin (pgadmin)")
	ui.typeText("g")
	ui.waitFor("db_host (optional, unlinked)")
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	checkNoTUIFiles(t)
}

func TestStackCompanionSettings(t *testing.T) {
	catalog, err := preset.Instances("")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ id, key, want string }{
		{"mariadb", "db_host", "mariadb"},
		{"mongodb", "db_host", "mongodb"},
		{"kafka", "bootstrap_servers", "kafka:19092"},
	} {
		got := stackCompanions(add.PresetRequest{ID: test.id, Overrides: map[string]any{"internal_port": int64(19092)}}, catalog)
		if len(got) != 1 || got[0].Overrides[test.key] != test.want {
			t.Errorf("%s suggested %+v", test.id, got)
		}
	}
	got := stackCompanions(add.PresetRequest{ID: "mysql", Name: "orders"}, catalog)
	if len(got) != 1 || got[0].ID != "phpmyadmin" || got[0].References["db_host"] != "orders" {
		t.Fatalf("named companion: %+v", got)
	}
	if got := stackCompanions(add.PresetRequest{ID: "redis"}, catalog); len(got) != 0 {
		t.Fatalf("unexpected companion: %+v", got)
	}
}

func TestServiceTUIStackKafkaCompanion(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "bundle.yaml", `format_version: 2
presets:
  - {id: kafka, name: events, params: {internal_port: 19092}}
  - {id: kafka, name: reports}
`)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("so")
	ui.waitFor("Open bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor("2. reports (kafka)")
	ui.typeText("r")
	ui.waitFor("kafka-ui for events")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · kafka-ui parameters")
	saveStackEntry(ui, "3. kafka-ui (kafka-ui)")
	ui.typeText("g")
	ui.waitFor("bootstrap_servers → events (kafka)")
	ui.press(tcell.KeyEscape)
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	ui.app.QueueUpdate(func() {
		view := ui.app.GetFocus().(*tview.TextView)
		if !strings.Contains(view.GetText(false), "KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: \"events:19092\"") {
			t.Error("Kafka UI preview did not use the requested internal listener")
		}
	})
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	checkNoTUIFiles(t)
}
