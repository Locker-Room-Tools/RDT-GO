package add

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rdt/internal/history"
)

func TestUndoRestoresSingleAndBatch(t *testing.T) {
	const original = "# preserve formatting\r\nservices: {app: {image: alpine, environment: [TOKEN=local-secret]}}"
	for _, tc := range []struct {
		name     string
		existing bool
		batch    bool
	}{
		{"existing single", true, false},
		{"existing batch", true, true},
		{"new single", false, false},
		{"new batch", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, "custom.yaml")
			paths := ComposeFiles{Output: path}
			if tc.existing {
				writeFixture(t, path, original)
			}
			keep := filepath.Join(project, "runtime-data")
			writeFixture(t, keep, "runtime files stay where they are")
			var err error
			if tc.batch {
				_, err = RunBatch(paths, "", []PresetRequest{{ID: "redis"}, {ID: "postgres"}}, false)
			} else {
				_, err = Run(paths, "redis", "", nil, Options{}, false)
			}
			if err != nil {
				t.Fatal(err)
			}
			beforePreview, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := Undo(path, true)
			if err != nil || preview.Status != Planned || !strings.Contains(preview.Diff, "-[redacted]") ||
				strings.Contains(preview.Diff, "local-secret") || strings.Contains(preview.Diff, "redis") {
				t.Fatalf("unexpected undo preview: %+v, %v", preview, err)
			}
			current, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(current, beforePreview) {
				t.Fatalf("preview changed Compose: %q, %v", current, err)
			}

			change, err := Undo(path, false)
			if err != nil || change.Status != Applied || change.OperationID != preview.OperationID {
				t.Fatalf("unexpected undo result: %+v, %v", change, err)
			}
			if tc.existing {
				current, err := os.ReadFile(path)
				if err != nil || string(current) != original {
					t.Fatalf("original bytes not restored: %q, %v", current, err)
				}
			} else {
				requireMissing(t, path)
			}
			current, err = os.ReadFile(keep)
			if err != nil || string(current) != "runtime files stay where they are" {
				t.Fatalf("unrelated file changed: %q, %v", current, err)
			}
			if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), "(undo) cannot be undone") {
				t.Fatalf("repeat undo was accepted: %v", err)
			}
			list, err := History(project)
			if err != nil || len(list.Entries) != 2 || list.Entries[0].Operation != history.Undo ||
				list.Entries[0].Status != history.Committed {
				t.Fatalf("unexpected journal after undo: %+v, %v", list, err)
			}
			requireMissing(t, filepath.Join(project, lockName))
		})
	}
}

func TestUndoRejectsEditedReplacedAndLinkedFiles(t *testing.T) {
	for _, change := range []string{"edited", "replaced", "symlink", "hardlink"} {
		t.Run(change, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, "compose.yaml")
			if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			second := filepath.Join(project, "second.yaml")
			switch change {
			case "edited":
				data = append(data, "# user's edit\n"...)
				writeFixture(t, path, string(data))
			case "replaced":
				writeFixture(t, second, string(data))
				if err := os.Rename(second, path); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Rename(path, second); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(second, path); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "hardlink":
				if err := os.Link(path, second); err != nil {
					t.Skipf("hardlinks unavailable: %v", err)
				}
			}
			shown, err := HistoryShow(project, 1)
			if err != nil || shown.UndoEligible || !shown.Entry.Reversible {
				t.Fatalf("history show did not report the recorded inverse as ineligible: %+v, %v", shown, err)
			}
			want := "was replaced, or has additional hard links"
			if change == "symlink" {
				want = "expected a regular file"
			}
			if !strings.Contains(shown.UndoReason, want) {
				t.Errorf("undo explanation = %q, want %q", shown.UndoReason, want)
			}
			if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), shown.UndoReason) {
				t.Fatalf("undo did not report the same refusal: %v", err)
			}
			onDisk, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(onDisk, data) {
				t.Fatalf("unsafe undo touched Compose: %q, %v", onDisk, err)
			}
		})
	}
}

func TestUndoRechecksPreparedPlanUnderLock(t *testing.T) {
	for _, change := range []string{"disk edit", "later operation"} {
		t.Run(change, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, "compose.yaml")
			if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(project)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			plan, err := planUndo(root, "compose.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if change == "disk edit" {
				writeFixture(t, path, string(plan.target.data)+"# edited after preview\n")
			} else if _, err := Run(ComposeFiles{Output: filepath.Join(project, "later.yaml")}, "postgres", "", nil, Options{}, false); err != nil {
				t.Fatal(err)
			}
			entry := historyEntry(history.Undo, plan.target, 1, nil)
			applied, err := apply(root, plan.target, nil, plan.restored, nil, false, entry, writeOptions{undo: &plan.entry})
			if err == nil || applied {
				t.Fatalf("stale plan was applied: %v, %v", applied, err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			requireMissing(t, filepath.Join(project, lockName))
		})
	}
}

func TestUndoPreservesFileReplacedBeforeMove(t *testing.T) {
	for _, restoring := range []bool{false, true} {
		project := t.TempDir()
		path := filepath.Join(project, "compose.yaml")
		if restoring {
			writeFixture(t, path, "services: {}\n")
		}
		if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(project)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		plan, err := planUndo(root, "compose.yaml")
		if err != nil {
			t.Fatal(err)
		}
		j, err := history.Open(root, false)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		latest, err := reversibleEntry(j, plan.target.name)
		if err != nil {
			t.Fatal(err)
		}
		if err := root.Mkdir(lockName, 0o700); err != nil {
			t.Fatal(err)
		}
		const external = "# another writer's complete replacement\n"
		writeFixture(t, filepath.Join(project, "external.yaml"), external)
		if err := root.Rename("external.yaml", plan.target.name); err != nil {
			t.Fatal(err)
		}
		var created []string
		applied, kept, err := publishUndo(root, plan.target, plan.restored, j, latest, func(*os.File) error { return nil }, &created)
		if applied || kept || err == nil || !strings.Contains(err.Error(), "changed during undo") {
			t.Fatalf("unexpected undo result: applied=%v, kept=%v, %v", applied, kept, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != external {
			t.Fatalf("replacement was lost: %q, %v", data, err)
		}
		requireMissing(t, filepath.Join(project, undoStagingPath))
	}
}

func TestUndoPreservesBothFilesWhenRollbackPathIsOccupied(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	plan, err := planUndo(root, "compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	j, err := history.Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	latest, err := reversibleEntry(j, plan.target.name)
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(lockName, 0o700); err != nil {
		t.Fatal(err)
	}
	var created []string
	const external = "# another writer recreated the output\n"
	applied, kept, err := publishUndo(root, plan.target, nil, j, latest, func(*os.File) error {
		return root.WriteFile(plan.target.name, []byte(external), 0o600)
	}, &created)
	if applied || !kept || !errors.Is(err, os.ErrExist) || !strings.Contains(err.Error(), strconv.Quote(filepath.Join(project, undoStagingPath))) {
		t.Fatalf("unexpected undo result: applied=%v, kept=%v, %v", applied, kept, err)
	}
	current, err := os.ReadFile(path)
	if err != nil || string(current) != external {
		t.Fatalf("another writer's file was overwritten: %q, %v", current, err)
	}
	staged, err := root.ReadFile(undoStagingPath)
	if err != nil || !bytes.Equal(staged, plan.target.data) {
		t.Fatalf("original file was lost: %q, %v", staged, err)
	}
}

func TestUndoRefusesMissingUnsupportedAndInterruptedHistory(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	if _, err := Undo(path, true); err == nil || !strings.Contains(err.Error(), "no recorded operations") {
		t.Fatalf("expected missing history error, got %v", err)
	}
	requireMissing(t, filepath.Join(state, "rdt"))
	paths := ComposeFiles{Output: path}
	if _, err := Run(paths, "redis", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(paths, "redis", false); err != nil {
		t.Fatal(err)
	}
	if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), "(remove) cannot be undone") {
		t.Fatalf("unsupported undo was accepted: %v", err)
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
	entry := history.Entry{Operation: history.Undo, Target: "compose.yaml", FileCount: 1}
	if err := j.Begin(&entry); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if shown, err := HistoryShow(project, entry.ID); err != nil || shown.UndoEligible ||
		shown.Entry.Status != history.Pending || !strings.Contains(shown.UndoReason, "is pending") {
		t.Fatalf("history show did not explain pending undo: %+v, %v", shown, err)
	}
	if _, err := Undo(path, true); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("pending undo was accepted: %v", err)
	}
	if _, err := History(project); err != nil {
		t.Fatal(err)
	}
	if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("interrupted undo was accepted: %v", err)
	}
}

func TestUndoConfirmationRejectsDifferentOperationWithSameID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	journal, err := history.Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	entries, err := journal.Entries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("read single operation: %+v, %v", entries, err)
	}
	recorded := entries[0]
	undo, err := UndoConfirmed(path, recorded.ID, func(plan UndoResult) bool {
		if plan.Status != Planned || plan.OperationID != recorded.ID {
			t.Fatalf("unexpected undo plan: %+v", plan)
		}
		db, err := sql.Open("sqlite", filepath.Join(journal.Directory, "history.sqlite3"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("DELETE FROM operations; UPDATE sqlite_sequence SET seq = 0 WHERE name = 'operations'"); err != nil {
			t.Fatal(err)
		}
		replacement := history.Entry{
			Operation: history.Batch, Target: recorded.Target, FileCount: recorded.FileCount,
			Reversible: true, Before: recorded.Before, After: recorded.After, Inverse: recorded.Inverse,
		}
		if err := journal.Begin(&replacement); err != nil || replacement.ID != recorded.ID {
			t.Fatalf("replace with same ID: %+v, %v", replacement, err)
		}
		file, err := root.Open(replacement.Target)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := journal.BindPublication(replacement, file); err != nil {
			t.Fatal(err)
		}
		if err := journal.Finish(replacement.ID, history.Committed); err != nil {
			t.Fatal(err)
		}
		return true
	})
	if undo.Status == Applied || err == nil || !strings.Contains(err.Error(), "changed while preparing undo") {
		t.Fatalf("approved a different operation with the same ID: %+v, %v", undo, err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("stale confirmation changed Compose: %q, %v", after, err)
	}
}

func TestUndoRollbackAndInterruptedDeletion(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "compose.yaml")
	if _, err := Run(ComposeFiles{Output: path}, "redis", "", nil, Options{}, false); err != nil {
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
	if _, err := db.Exec(`CREATE TRIGGER fail_prepare BEFORE UPDATE OF publication ON operations
		BEGIN SELECT RAISE(FAIL, 'test preparation failure'); END`); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if undo, err := Undo(path, false); undo.Status == Applied || err == nil {
		t.Fatalf("failed undo reported success: %+v, %v", undo, err)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(onDisk, before) {
		t.Fatalf("failed undo changed Compose: %q, %v", onDisk, err)
	}
	requireMissing(t, filepath.Join(project, lockName))
	list, err = History(project)
	if err != nil || len(list.Entries) != 1 {
		t.Fatalf("failed undo changed history: %+v, %v", list, err)
	}
	if _, err := db.Exec(`DROP TRIGGER fail_prepare;
		CREATE TRIGGER fail_finish BEFORE UPDATE OF status ON operations
		BEGIN SELECT RAISE(FAIL, 'test finalization failure'); END`); err != nil {
		t.Fatal(err)
	}
	if undo, err := Undo(path, false); undo.Status != Applied || err == nil || !strings.Contains(err.Error(), "changes applied") {
		t.Fatalf("applied undo lost status: %+v, %v", undo, err)
	}
	requireMissing(t, path)
	if _, err := db.Exec("DROP TRIGGER fail_finish"); err != nil {
		t.Fatal(err)
	}
	list, err = History(project)
	if err != nil || len(list.Entries) != 2 || list.Entries[0].Status != history.Committed || list.Entries[0].Operation != history.Undo {
		t.Fatalf("interrupted deletion did not recover: %+v, %v", list, err)
	}
	if _, err := Undo(path, false); err == nil || !strings.Contains(err.Error(), "interrupted write") {
		t.Fatalf("undo proceeded despite stale project lock: %v", err)
	}
}
