package add

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/history"
)

func TestUndoShippedCompanionBundle(t *testing.T) {
	bundle, err := os.Open(filepath.Join("..", "..", "examples", "bundles", "prometheus-grafana.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	requests, err := ParseBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	writeFixture(t, filepath.Join(project, ".env"), "TOKEN=preserve-environment\n")
	writeFixture(t, filepath.Join(project, "outside.txt"), "preserve unrelated data")
	result, err := RunBundle(ComposeFiles{Output: path}, "", requests, false)
	if err != nil || len(result.Files) != 3 {
		t.Fatalf("bundle add: %+v, %v", result, err)
	}
	shown, err := HistoryShow(project, 1)
	if err != nil || !shown.UndoEligible || shown.Entry.Companions == nil {
		t.Fatalf("bundle ownership: %+v, %v", shown, err)
	}
	report, err := json.Marshal(shown)
	if err != nil || bytes.Contains(report, []byte(`"publication"`)) || bytes.Contains(report, []byte(`"companions"`)) {
		t.Fatalf("history detail exposed private metadata: %s, %v", report, err)
	}
	preview, err := Undo(path, true)
	if err != nil || preview.Status != Planned || len(preview.Files) != 3 {
		t.Fatalf("bundle undo preview: %+v, %v", preview, err)
	}
	if strings.Count(preview.Diff, "+++ /dev/null") != 3 ||
		!strings.Contains(preview.Diff, "-[redacted]") || strings.Contains(preview.Diff, "http://prometheus:9090") {
		t.Fatalf("unexpected preview: %q", preview.Diff)
	}
	if result, err := Undo(path, false); err != nil || result.Status != Applied || len(result.Files) != 3 {
		t.Fatalf("bundle undo: %+v, %v", result, err)
	}
	for _, file := range result.Files {
		requireMissing(t, filepath.Join(project, filepath.FromSlash(file.Path)))
	}
	requireMissing(t, filepath.Join(project, lockName))
	for name, want := range map[string]string{".env": "TOKEN=preserve-environment\n", "outside.txt": "preserve unrelated data"} {
		if got, err := os.ReadFile(filepath.Join(project, name)); err != nil || string(got) != want {
			t.Errorf("%s changed: %q, %v", name, got, err)
		}
	}
}

func TestUndoSingleWithCompanion(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	const original = "services: {app: {image: alpine, environment: [TOKEN=local-private-value]}}\n"
	writeFixture(t, path, original)
	if _, err := Run(ComposeFiles{Output: path}, "prometheus", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	preview, err := Undo(path, true)
	if err != nil || len(preview.Files) != 2 || strings.Contains(preview.Diff, "local-private-value") {
		t.Fatalf("single undo preview: %+v, %v", preview, err)
	}
	if _, err := Undo(path, false); err != nil {
		t.Fatal(err)
	}
	if actual, err := os.ReadFile(path); err != nil || string(actual) != original {
		t.Fatalf("original Compose was not restored: %q, %v", actual, err)
	}
	requireMissing(t, filepath.Join(project, "prometheus", "prometheus.yml"))
}

func TestUndoRefusesUncertainCompanions(t *testing.T) {
	for _, change := range []struct {
		name string
		want string
	}{
		{"edited", "edited, replaced, or relinked"},
		{"replaced", "edited, replaced, or relinked"},
		{"hard-linked", "edited, replaced, or relinked"},
		{"shared", "may still be referenced"},
		{"dynamic", "cannot verify companion references"},
		{"external", "cannot verify companion references"},
	} {
		t.Run(change.name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, "compose.yaml")
			if _, err := Run(ComposeFiles{Output: path}, "prometheus", "", nil, Options{}, false); err != nil {
				t.Fatal(err)
			}
			companion := filepath.Join(project, "prometheus", "prometheus.yml")
			original, err := os.ReadFile(companion)
			if err != nil {
				t.Fatal(err)
			}
			switch change.name {
			case "edited":
				original = append(original, []byte("\n# external edit\n")...)
				writeFixture(t, companion, string(original))
			case "replaced":
				next := filepath.Join(project, "next")
				writeFixture(t, next, string(original))
				if err := os.Rename(next, companion); err != nil {
					t.Fatal(err)
				}
			case "hard-linked":
				if err := os.Link(companion, filepath.Join(project, "alias")); err != nil {
					t.Skipf("hard links unavailable: %v", err)
				}
			case "shared":
				writeFixture(t, filepath.Join(project, "custom.yaml"), "services: {app: {image: alpine, volumes: ['./prometheus:/etc/shared']}}\n")
			case "dynamic":
				writeFixture(t, filepath.Join(project, "custom.yaml"), "services: {app: {image: alpine, volumes: ['${CONFIG_PATH}:/etc/shared']}}\n")
			case "external":
				writeFixture(t, filepath.Join(project, "custom.yaml"), "include: [../another/compose.yaml]\n")
			}
			shown, err := HistoryShow(project, 1)
			if err != nil || shown.UndoEligible || !strings.Contains(shown.UndoReason, change.want) {
				t.Fatalf("history show did not explain refusal: %+v, %v", shown, err)
			}
			if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), change.want) {
				t.Fatalf("undo did not refuse: %v", err)
			}
			if data, err := os.ReadFile(companion); err != nil || !bytes.Equal(data, original) {
				t.Fatalf("refused undo changed companion: %q, %v", data, err)
			}
			requireMissing(t, filepath.Join(project, lockName))
		})
	}
}

func TestUndoCompanionRollbackAndInterruptedRecovery(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	if _, err := Run(ComposeFiles{Output: path}, "prometheus", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	list, err := History(project)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(list.StateDir, "history.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const prepareError = "test preparation failure"
	if _, err := db.Exec(`CREATE TRIGGER fail_prepare BEFORE UPDATE OF publication ON operations
		BEGIN SELECT RAISE(FAIL, '` + prepareError + `'); END`); err != nil {
		t.Fatal(err)
	}
	companionRel := filepath.Join("prometheus", "prometheus.yml")
	companion := filepath.Join(project, companionRel)
	original, err := os.ReadFile(companion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), prepareError) {
		t.Fatalf("expected rollback after staging: %v", err)
	}
	if data, err := os.ReadFile(companion); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("rollback did not restore companion: %q, %v", data, err)
	}
	requireMissing(t, filepath.Join(project, lockName))
	if _, err := db.Exec(`DROP TRIGGER fail_prepare;
		CREATE TRIGGER fail_finish BEFORE UPDATE OF status ON operations
		BEGIN SELECT RAISE(FAIL, 'test finalization failure'); END`); err != nil {
		t.Fatal(err)
	}
	if result, err := Undo(path, false); result.Status != Applied || err == nil {
		t.Fatalf("finalization failure lost applied status: %+v, %v", result, err)
	}
	requireMissing(t, companion)
	staged := filepath.Join(project, undoCompanionDir, companionRel)
	if data, err := os.ReadFile(staged); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("interrupted undo discarded the staged companion: %q, %v", data, err)
	}
	report := Doctor(path)
	if report.Status != "needs_attention" || len(report.Operations) != 1 || report.Operations[0].Status != history.Pending {
		t.Fatalf("doctor did not surface pending compound undo: %+v", report)
	}
	if _, err := db.Exec("DROP TRIGGER fail_finish"); err != nil {
		t.Fatal(err)
	}
	list, err = History(project)
	if err != nil || len(list.Entries) != 2 || list.Entries[0].Status != history.Interrupted {
		t.Fatalf("compound undo did not remain available for manual recovery: %+v, %v", list, err)
	}
	if data, err := os.ReadFile(staged); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("journal recovery changed the staged companion: %q, %v", data, err)
	}
}

func TestUndoCompanionsPreserveOccupiedPaths(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	if _, err := Run(ComposeFiles{Output: path}, "prometheus", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	j, err := history.Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	entry, err := reversibleEntry(j, "compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planUndoEntry(root, j, entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(lockName, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(undoCompanionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(undoCompanionDir, "previous")
	writeFixture(t, filepath.Join(project, old), "previous recovery data")
	var stages []stagedCompanion
	var dirs []string
	if err := stageUndoCompanions(root, j, plan.companions, &stages, &dirs); err == nil || len(stages) != 0 || len(dirs) != 0 {
		t.Fatalf("reused old staging directory: %v", err)
	}
	if got, err := root.ReadFile(old); err != nil || string(got) != "previous recovery data" {
		t.Fatalf("staging changed previous recovery data: %q, %v", got, err)
	}
	if err := root.Remove(old); err != nil {
		t.Fatal(err)
	}
	if err := root.Remove(undoCompanionDir); err != nil {
		t.Fatal(err)
	}
	if err := stageUndoCompanions(root, j, plan.companions, &stages, &dirs); err != nil {
		t.Fatal(err)
	}
	original := stages[0].original
	writeFixture(t, filepath.Join(project, original), "new writer data")
	if err := finishUndoCompanions(root, stages, dirs, false); err == nil {
		t.Fatal("rollback overwrote a newly occupied path")
	}
	if got, err := root.ReadFile(original); err != nil || string(got) != "new writer data" {
		t.Fatalf("rollback changed new writer data: %q, %v", got, err)
	}
	if got, err := root.ReadFile(stages[0].moved.name); err != nil || !bytes.Equal(got, plan.companions[0].file.data) {
		t.Fatalf("rollback discarded the staged companion: %q, %v", got, err)
	}
}
