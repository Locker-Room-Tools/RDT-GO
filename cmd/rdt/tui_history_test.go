package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/add"
	"rdt/internal/history"
)

func TestServiceTUIHistoryUndo(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {app: {image: alpine, environment: [TOKEN=synthetic-secret]}}\n")
	paths := add.ComposeFiles{Output: "compose.yaml"}
	if _, err := add.Run(paths, "redis", "", nil, add.Options{}, false); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := add.Run(paths, "prometheus", "", nil, add.Options{}, false); err != nil {
		t.Fatal(err)
	}
	applied, err := os.ReadFile(paths.Output)
	if err != nil {
		t.Fatal(err)
	}

	ui := startTUITest(t)
	ui.waitFor("H History")
	ui.typeText("/H")
	ui.waitFor("Search ID: H")
	ui.press(tcell.KeyEscape)
	ui.typeText("H")
	ui.waitFor("Project history")
	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("undo only considers the latest entry")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Project history")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Undo eligible")
	ui.typeText("p")
	frame := ui.waitFor("a/prometheus/prometheus.yml")
	if !strings.Contains(frame, "Undo history entry 2 · Preview") || !strings.Contains(frame, "-[redacted]") ||
		strings.Contains(frame, "synthetic-secret") {
		t.Fatalf("unexpected undo preview:\n%s", frame)
	}
	ui.press(tcell.KeyEnter, tcell.KeyEscape)
	ui.waitFor("Undo eligible")
	checkTUIFile(t, paths.Output, string(applied))

	ui.typeText("p")
	ui.waitFor("Confirm Undo")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Undid history entry 2.")
	checkTUIFile(t, paths.Output, string(previous))
	companion := filepath.Join("prometheus", "prometheus.yml")
	if _, err := os.Stat(companion); !os.IsNotExist(err) {
		t.Fatalf("companion was not removed: %v", err)
	}
	ui.press(tcell.KeyEnter)
	ui.waitFor("(undo) cannot be undone")
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIHistoryRefusesStalePreview(t *testing.T) {
	t.Chdir(t.TempDir())
	paths := add.ComposeFiles{Output: "compose.yaml"}
	if _, err := add.Run(paths, "redis", "", nil, add.Options{}, false); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	ui := startTUITest(t)
	ui.waitFor("H History")
	ui.typeText("H")
	ui.press(tcell.KeyEnter)
	ui.waitFor("Undo eligible")
	ui.typeText("p")
	ui.waitFor("Confirm Undo")

	other := add.ComposeFiles{Output: "another.yml"}
	if _, err := add.Run(other, "prometheus", "", nil, add.Options{}, false); err != nil {
		t.Fatal(err)
	}
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	frame := ui.waitFor("build a new preview to retry")
	if !strings.Contains(frame, "undo only considers the latest entry") {
		t.Fatalf("detail did not show why the preview became stale:\n%s", frame)
	}
	checkTUIFile(t, paths.Output, string(original))
	report, err := add.History(".")
	if err != nil || len(report.Entries) != 2 || report.Entries[0].Target != other.Output {
		t.Fatalf("stale confirmation changed history: %+v, %v", report, err)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestServiceTUIHistoryEmptyAndInterrupted(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	other := t.TempDir()
	path := filepath.Join(other, "compose.yaml")
	writeTUIFile(t, path, "services: {}\n")
	journalDir := pendingTUIHistory(t, other)

	ui := startTUITest(t)
	ui.waitFor("H History")
	ui.typeText("H")
	ui.waitFor("No project history.")
	ui.press(tcell.KeyEnter, tcell.KeyF3)
	ui.waitFor("Write to")
	ui.typeText(path)
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("interrupted")
	ui.press(tcell.KeyEnter)
	frame := ui.waitFor("follow the recovery instructions")
	if strings.Contains(frame, "p Preview undo") {
		t.Fatalf("interrupted operation offered undo:\n%s", frame)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
	if _, err := os.Stat(filepath.Join(journalDir, "history.sqlite3")); err != nil {
		t.Fatalf("journal became unavailable: %v", err)
	}
	checkTUIFile(t, path, "services: {}\n")
}

func TestServiceTUIHistoryKeepsRecoveryErrorsPrivate(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeTUIFile(t, "compose.yaml", "services: {}\n")
	journalDir := pendingTUIHistory(t, dir)
	db, err := sql.Open("sqlite", filepath.Join(journalDir, "history.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fail_recovery BEFORE UPDATE OF status ON operations
		BEGIN SELECT RAISE(FAIL, 'synthetic-recovery-secret'); END`); err != nil {
		t.Fatal(err)
	}
	ui := startTUITest(t)
	ui.waitFor("H History")
	ui.typeText("H")
	frame := ui.waitFor("Unable to read or recover project history")
	if strings.Contains(frame, "synthetic-recovery-secret") {
		t.Fatalf("history exposed a private recovery error:\n%s", frame)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func pendingTUIHistory(t *testing.T, dir string) string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	journal, err := history.Open(root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	entry := history.Entry{Operation: history.Add, Target: "compose.yaml", FileCount: 1}
	if err := journal.Begin(&entry); err != nil {
		t.Fatal(err)
	}
	return journal.Directory
}
