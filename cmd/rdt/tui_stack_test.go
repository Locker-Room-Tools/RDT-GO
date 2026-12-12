package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
)

func TestServiceTUIStackOrderCancelExportAndApply(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var output bytes.Buffer
	ui := startTUITestWithOutput(t, &output, 32, 16)
	ui.waitFor("Presets · Built-in")
	ui.typeText("s")
	ui.waitFor("Stack builder · v1")
	chooseStackPreset(ui, "postgres")
	ui.press(tcell.KeyTab)
	replaceStackText(ui, 4, "15432")
	saveStackEntry(ui, "1. postgres")
	chooseStackPreset(ui, "redis")
	saveStackEntry(ui, "2. redis")
	ui.typeText("u")
	ui.waitFor("1. redis")

	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("Stack · postgres parameters")
	ui.press(tcell.KeyTab)
	replaceStackText(ui, 5, "15433")
	ui.press(tcell.KeyEscape)
	ui.waitFor("2. postgres")
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitFor("Presets · Built-in")
	checkNoTUIFiles(t)
	ui.typeText("s")
	ui.waitFor("1. redis")

	writeTUIFile(t, "bundle.yaml", "existing bundle\n")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor("already exists")
	checkTUIFile(t, "bundle.yaml", "existing bundle\n")
	ui.typeText("stack.yaml")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "stack.yaml".`)
	requests := readStackTestBundle(t, "stack.yaml")
	if len(requests) != 2 || requests[0].ID != "redis" || requests[1].ID != "postgres" || requests[1].Overrides["port"] != int64(15432) {
		t.Fatalf("saved draft = %#v", requests)
	}
	paths := add.ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}
	cliPlan, err := add.RunBundle(paths, "", requests, true)
	if err != nil {
		t.Fatal(err)
	}
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	ui.app.QueueUpdate(func() {
		view, ok := ui.app.GetFocus().(*tview.TextView)
		if !ok || view.GetText(false) != newDiffView(portReport(cliPlan)+cliPlan.Diff).GetText(false) {
			t.Error("stack preview differs from the CLI bundle plan")
		}
	})
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied 2 presets.")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	if want := "Applied changes to " + paths.Output + "\n"; output.String() != want {
		t.Fatalf("apply output = %q, want %q", output.String(), want)
	}
	compose, err := os.ReadFile(paths.Output)
	if err != nil || !strings.Contains(string(compose), "15432:5432") ||
		strings.Index(string(compose), "redis:") >= strings.Index(string(compose), "postgres:") {
		t.Fatalf("applied Compose = %q, %v", compose, err)
	}
}

func TestServiceTUIStackNamedReferencesAndLaterConflict(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("sn")
	ui.waitFor("Stack builder · v2")
	chooseStackPreset(ui, "postgres")
	saveStackEntry(ui, "1. postgres (postgres)")
	chooseStackPreset(ui, "postgres")
	saveStackEntry(ui, "2. postgres-2 (postgres)")
	chooseStackPreset(ui, "pgadmin")
	ui.press(tcell.KeyTab)
	ui.typeText("postgres-2")
	saveStackEntry(ui, "3. pgadmin (pgadmin)")
	ui.typeText("p")
	ui.waitFor("fixed published port 5432")
	checkNoTUIFiles(t)

	ui.press(tcell.KeyEscape, tcell.KeyUp, tcell.KeyEnter)
	ui.waitFor("Stack · postgres parameters")
	replaceStackText(ui, len("postgres-2"), "reporting-db")
	ui.press(tcell.KeyTab, tcell.KeyTab)
	replaceStackText(ui, 4, "15433")
	saveStackEntry(ui, "2. reporting-db (postgres)")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "bundle.yaml".`)
	requests := readStackTestBundle(t, "bundle.yaml")
	if len(requests) != 3 || requests[1].Name != "reporting-db" || requests[1].Overrides["port"] != int64(15433) ||
		requests[2].References["db_host"] != "reporting-db" {
		t.Fatalf("named round trip = %#v", requests)
	}
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	const changedProject = "services: {existing: {image: alpine}}\n"
	writeTUIFile(t, "compose.yaml", changedProject)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Stack · Apply failed")
	checkTUIFile(t, "compose.yaml", changedProject)
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIStackRefusesToExportSecretInput(t *testing.T) {
	ui := openStackTestPrivateCatalog(t, "")
	ui.typeText("s")
	ui.waitFor("Stack builder · v1")
	chooseStackPreset(ui, "private")
	const marker = "secret-stack-input-marker"
	ui.typeText(marker)
	ui.press(tcell.KeyF4)
	if frame := ui.waitFor("1. private"); strings.Contains(frame, "Suggested companions") {
		t.Fatal("custom catalog offered built-in companions")
	}
	ui.typeText("w")
	if frame := ui.waitFor(`secret parameter "token"`); strings.Contains(frame, marker) {
		t.Fatal("export error exposed the secret")
	}
	if _, err := os.Stat("bundle.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("secret export left a bundle file: %v", err)
	}
	ui.press(tcell.KeyEscape)
	ui.waitFor("1. private")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIStackAndSingleUseHiddenSecretDefault(t *testing.T) {
	const marker = "hidden-preset-default-marker"
	ui := openStackTestPrivateCatalog(t, ", default: "+marker)
	ui.press(tcell.KeyEnter)
	if frame := ui.waitFor("private · Parameters"); strings.Contains(frame, marker) {
		t.Fatal("single preset form exposed the hidden default")
	}
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("private · Preview")
	checkPrivateFilePreview(ui, marker)
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitFor("Presets · presets")

	ui.typeText("s")
	ui.waitFor("Stack builder · v1")
	if frame := chooseStackPreset(ui, "private"); strings.Contains(frame, marker) {
		t.Fatal("stack preset form exposed the hidden default")
	}
	saveStackEntry(ui, "1. private")
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	checkPrivateFilePreview(ui, marker)
	ui.press(tcell.KeyEscape)
	ui.waitFor("1. private")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "bundle.yaml".`)
	data, err := os.ReadFile("bundle.yaml")
	if err != nil || bytes.Contains(data, []byte(marker)) || bytes.Contains(data, []byte("token:")) {
		t.Fatalf("saved bundle included a secret override or could not be read: %v", err)
	}
	checkNoTUIFiles(t)
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func checkPrivateFilePreview(ui *tuiTestDriver, marker string) {
	ui.t.Helper()
	checkStackPreviewPrivate(ui, marker)
	ui.typeText("f")
	ui.waitFor("Preview · Files")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Preview · File diff")
	checkStackPreviewPrivate(ui, marker)
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
}

func checkStackPreviewPrivate(ui *tuiTestDriver, marker string) {
	ui.t.Helper()
	ui.app.QueueUpdate(func() {
		view, ok := ui.app.GetFocus().(*tview.TextView)
		if !ok || strings.Contains(view.GetText(false), marker) || !strings.Contains(view.GetText(false), "redacted") {
			ui.t.Error("preview did not redact the preset default")
		}
	})
}

func openStackTestPrivateCatalog(t *testing.T, defaultField string) *tuiTestDriver {
	t.Helper()
	t.Chdir(t.TempDir())
	presetDir := filepath.Join("presets", "private")
	if err := os.MkdirAll(presetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTUIFile(t, filepath.Join(presetDir, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  token: {type: string, required: true, secret: true`+defaultField+`}
`)
	writeTUIFile(t, filepath.Join(presetDir, "compose.tmpl"), `services:
  private:
    image: alpine
    environment:
      TOKEN: {{ .Params.token | quote }}
`)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.press(tcell.KeyCtrlO)
	ui.waitFor("Catalog directory")
	ui.typeText("presets")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Presets · presets")
	return ui
}

func TestWriteStackBundleRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.yaml")
	link := filepath.Join(dir, "bundle.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if err := writeStackBundle(link, []byte("new bundle")); err == nil {
		t.Fatal("save followed a symlink")
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink destination status = %v", err)
	}
	if linkTo, err := os.Readlink(link); err != nil || linkTo != target {
		t.Fatalf("link changed to %q, %v", linkTo, err)
	}
}

func chooseStackPreset(ui *tuiTestDriver, id string) string {
	ui.t.Helper()
	ui.typeText("a")
	ui.waitFor("Stack · Add preset")
	ui.typeText("/" + id)
	ui.waitFor("Search ID: " + id)
	ui.press(tcell.KeyEnter)
	return ui.waitFor("Stack · " + id + " parameters")
}

func replaceStackText(ui *tuiTestDriver, oldLength int, value string) {
	ui.t.Helper()
	ui.press(tcell.KeyEnd)
	for range oldLength {
		ui.press(tcell.KeyBackspace2)
	}
	ui.typeText(value)
}

func saveStackEntry(ui *tuiTestDriver, expected string) {
	ui.t.Helper()
	ui.press(tcell.KeyF4)
	ui.waitFor(expected)
}

func readStackTestBundle(t *testing.T, path string) []add.PresetRequest {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	requests, err := add.ParseBundle(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return requests
}

func TestServiceTUIStackSQLReference(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("sn")
	ui.waitFor("Stack builder · v2")
	chooseStackPreset(ui, "mysql")
	saveStackEntry(ui, "1. mysql (mysql)")
	chooseStackPreset(ui, "mariadb")
	saveStackEntry(ui, "2. mariadb (mariadb)")
	if frame := chooseStackPreset(ui, "phpmyadmin"); !strings.Contains(frame, "Compatible instances: mysql, mariadb") {
		t.Fatalf("missing compatible instances in %q", frame)
	}
	replaceStackText(ui, len("phpmyadmin"), "admin")
	ui.press(tcell.KeyF3)
	ui.waitFor("Selected mysql for db_host")
	ui.press(tcell.KeyF3)
	ui.waitFor("Selected mariadb for db_host")
	ui.press(tcell.KeyF3)
	ui.waitFor("Selected mysql for db_host")
	ui.press(tcell.KeyF3)
	ui.waitFor("Selected mariadb for db_host")
	saveStackEntry(ui, "3. admin (phpmyadmin)")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor(`Saved "bundle.yaml".`)
	requests := readStackTestBundle(t, "bundle.yaml")
	if len(requests) != 3 || requests[2].Name != "admin" || requests[2].References["db_host"] != "mariadb" {
		t.Fatalf("SQL references: %+v", requests)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIStackForwardReference(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("sn")
	ui.waitFor("Stack builder · v2")
	if frame := chooseStackPreset(ui, "grafana"); !strings.Contains(frame, "Reference a prometheus instance by name.") {
		t.Fatal("missing forward reference hint")
	}
	ui.press(tcell.KeyF3, tcell.KeyTab)
	ui.typeText("metrics")
	saveStackEntry(ui, "1. grafana (grafana)")
	chooseStackPreset(ui, "prometheus")
	replaceStackText(ui, len("prometheus"), "metrics")
	saveStackEntry(ui, "2. metrics (prometheus)")
	ui.typeText("w")
	ui.waitFor("Save bundle YAML")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Saved \"bundle.yaml\".")
	if got := readStackTestBundle(t, "bundle.yaml")[0].References["prometheus_url"]; got != "metrics" {
		t.Fatalf("forward reference = %q", got)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIStackDependencyNavigation(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("sng")
	ui.waitFor("Add a named preset")
	chooseStackPreset(ui, "postgres")
	saveStackEntry(ui, "1. postgres (postgres)")
	chooseStackPreset(ui, "grafana")
	saveStackEntry(ui, "2. grafana (grafana)")
	ui.typeText("g")
	if frame := ui.waitFor("prometheus_url → required: prometheus"); !strings.Contains(frame, "! grafana") ||
		!strings.Contains(frame, "Unresolved: 1") || !strings.Contains(frame, "No outgoing references") {
		t.Fatalf("incomplete draft: %s", frame)
	}
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · grafana parameters")
	ui.press(tcell.KeyTab)
	ui.typeText("postgres")
	saveStackEntry(ui, "2. grafana (grafana)")
	ui.typeText("g")
	ui.waitFor("postgres (expected prometheus)")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Stack builder · v2")
	chooseStackPreset(ui, "prometheus")
	saveStackEntry(ui, "3. prometheus (prometheus)")
	ui.typeText("g")
	ui.waitFor("Stack · Dependencies")
	ui.press(tcell.KeyUp, tcell.KeyEnter)
	ui.waitFor("Stack · grafana parameters")
	ui.press(tcell.KeyF3)
	ui.waitFor("Selected prometheus")
	saveStackEntry(ui, "2. grafana (grafana)")
	ui.typeText("g")
	if frame := ui.waitFor("prometheus_url → prometheus (prometheus)"); !strings.Contains(frame, "Unresolved: 0") {
		t.Fatal("expected a resolved reference")
	}
	ui.press(tcell.KeyEscape, tcell.KeyDown, tcell.KeyDelete)
	ui.typeText("g")
	ui.waitFor("prometheus_url → prometheus (missing)")
	ui.press(tcell.KeyEscape)
	chooseStackPreset(ui, "pgadmin")
	ui.press(tcell.KeyTab)
	replaceStackText(ui, len("postgres"), "")
	saveStackEntry(ui, "3. pgadmin (pgadmin)")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Stack · pgadmin parameters")
	saveStackEntry(ui, "3. pgadmin (pgadmin)")
	ui.typeText("g")
	ui.waitFor("db_host (optional, unlinked)")
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	checkNoTUIFiles(t)
}

func TestServiceTUIStackPreviewFileNavigation(t *testing.T) {
	t.Chdir(t.TempDir())
	const original = "services:\n  app:\n    image: alpine\n"
	writeTUIFile(t, "compose.yaml", original)
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("s")
	ui.waitFor("Stack builder")
	chooseStackPreset(ui, "prometheus")
	saveStackEntry(ui, "1. prometheus")
	ui.typeText("p")
	ui.waitFor("Stack · Preview")
	ui.typeText("f")
	if frame := ui.waitFor(`update  "compose.yaml"`); !strings.Contains(frame, `create  "prometheus/prometheus.yml"`) {
		t.Fatalf("missing companion: %s", frame)
	}
	ui.press(tcell.KeyEnter)
	if frame := ui.waitFor("+++ b/compose.yaml"); strings.Contains(frame, "scrape_interval") {
		t.Fatal("Compose diff includes companion file content")
	}
	ui.press(tcell.KeyEscape, tcell.KeyDown, tcell.KeyEnter)
	if frame := ui.waitFor("scrape_interval: 15s"); strings.Contains(frame, "+++ b/compose.yaml") {
		t.Fatal("companion diff includes Compose content")
	}
	ui.press(tcell.KeyTab, tcell.KeyEnter, tcell.KeyF2)
	ui.waitFor("Compose target")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Preview · File diff")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitFor("Stack · Preview")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Stack builder")
	checkTUIFile(t, "compose.yaml", original)
	if _, err := os.Stat("prometheus"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview created a directory: %v", err)
	}

	ui.typeText("pf")
	ui.waitFor("Preview · Files")
	const changed = original + "  other: {image: busybox}\n"
	writeTUIFile(t, "compose.yaml", changed)
	ui.press(tcell.KeyEscape, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Stack · Apply failed")
	checkTUIFile(t, "compose.yaml", changed)
	ui.press(tcell.KeyEscape)
	ui.waitFor("Stack builder")
	ui.typeText("pf")
	ui.waitFor("Preview · Files")
	ui.press(tcell.KeyEscape, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Stack · Next steps")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Applied 1 preset.")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	for path, want := range map[string]string{"compose.yaml": "prometheus:", "prometheus/prometheus.yml": "scrape_interval: 15s"} {
		if data, err := os.ReadFile(path); err != nil || !bytes.Contains(data, []byte(want)) {
			t.Fatalf("applied %s = %q, %v", path, data, err)
		}
	}
}
