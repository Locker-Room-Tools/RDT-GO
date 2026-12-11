package add

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rdt/internal/history"
)

func TestHistoryRecordsBatchAndEnvironmentWithoutValues(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("RDT_HISTORY_TEST_SECRET", "")
	os.Unsetenv("RDT_HISTORY_TEST_SECRET")
	project := t.TempDir()
	other := t.TempDir()
	paths := ComposeFiles{Output: filepath.Join(project, "compose.yaml")}
	const composeSecret = "embedded-compose-secret-10a60ea771"
	original := "services:\n  app:\n    image: alpine\n    environment:\n      KEY: " + composeSecret +
		"\n      SECRET: ${RDT_HISTORY_TEST_SECRET:?required}\n"
	writeFixture(t, paths.Output, original)
	requests := []PresetRequest{{ID: "redis"}, {ID: "postgres"}}
	if _, err := RunBatch(paths, "", requests, true); err != nil {
		t.Fatal(err)
	}
	noHistory, err := History(project)
	if err != nil || len(noHistory.Entries) != 0 {
		t.Fatalf("preview history: %+v, %v", noHistory, err)
	}
	requireMissing(t, filepath.Join(state, "rdt"))

	if _, err := RunBatch(paths, "", requests, false); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareEnvironment([]string{paths.Output}, EnvironmentOptions{Generate: []string{"RDT_HISTORY_TEST_SECRET"}}); err != nil {
		t.Fatal(err)
	}
	result, err := History(project)
	if err != nil || len(result.Entries) != 2 {
		t.Fatalf("applied history: %+v, %v", result, err)
	}
	env, batch := result.Entries[0], result.Entries[1]
	if env.Status != history.Committed || env.Operation != history.Environment || env.Reversible ||
		batch.Status != history.Committed || batch.Operation != history.Batch || !batch.Reversible || batch.FileCount != 1 || len(batch.Inverse) == 0 {
		t.Fatalf("unexpected history: %+v", result.Entries)
	}
	empty, err := History(other)
	if err != nil || len(empty.Entries) != 0 || empty.StateDir == result.StateDir {
		t.Fatalf("another project's history: %+v, %v", empty, err)
	}
	requireMissing(t, empty.StateDir)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(project, alias); err == nil {
		same, err := History(alias)
		if err != nil || same.StateDir != result.StateDir || len(same.Entries) != 2 {
			t.Fatalf("alias history: %+v, %v", same, err)
		}
	}
	envBytes, err := os.ReadFile(filepath.Join(project, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	_, secret, found := bytes.Cut(bytes.TrimSpace(envBytes), []byte("="))
	if !found || len(secret) < 16 {
		t.Fatal("expected a generated secret")
	}
	envHash, secretHash := sha256.Sum256(envBytes), sha256.Sum256(secret)
	files, err := os.ReadDir(result.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(result.StateDir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range [][]byte{[]byte(composeSecret), secret, envHash[:], secretHash[:]} {
			if bytes.Contains(data, private) {
				t.Fatalf("private content in history file %s", file.Name())
			}
		}
	}
}

func TestHistoryRecoversTerminatedWrite(t *testing.T) {
	const target = "compose.yaml"
	before := []byte("services: {}\n")
	after := []byte("services: {new: {image: alpine}}\n")
	if crash := os.Getenv("RDT_TEST_HISTORY_CRASH"); crash != "" {
		root, err := os.OpenRoot(os.Getenv("RDT_TEST_HISTORY_PROJECT"))
		if err != nil {
			t.Fatal(err)
		}
		journal, err := history.Open(root, true)
		if err != nil {
			t.Fatal(err)
		}
		if locked, err := journal.Lock(false); err != nil || !locked {
			t.Fatalf("lock journal: %v, %v", locked, err)
		}
		if err := root.Mkdir(lockName, 0o700); err != nil {
			t.Fatal(err)
		}
		if crash == "undo-published" {
			entry := history.Entry{Operation: history.Undo, Target: target, FileCount: 1,
				Before: journal.Fingerprint(target, before, true)}
			if err := journal.Begin(&entry); err != nil {
				t.Fatal(err)
			}
			file, err := root.Open(target)
			if err != nil {
				t.Fatal(err)
			}
			if err := journal.BindPublication(entry, file); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			if err := root.Rename(target, undoStagingPath); err != nil {
				t.Fatal(err)
			}
			os.Exit(23)
		}
		entry := history.Entry{
			Operation: history.Add, Target: target, FileCount: 1,
			Before: journal.Fingerprint(target, before, true), After: journal.Fingerprint(target, after, true),
		}
		if err := journal.Begin(&entry); err != nil {
			t.Fatal(err)
		}
		staged := filepath.Join(lockName, "staged")
		file, err := root.OpenFile(staged, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := journal.BindPublication(entry, file); err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(after); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if crash == "published" {
			if err := root.Rename(staged, target); err != nil {
				t.Fatal(err)
			}
		}
		os.Exit(23)
	}
	for _, stage := range []string{"published", "before-publication", "external-writer", "undo-published"} {
		t.Run(stage, func(t *testing.T) {
			project := t.TempDir()
			writeFixture(t, filepath.Join(project, target), string(before))
			child := exec.Command(os.Args[0], "-test.run=^TestHistoryRecoversTerminatedWrite$")
			child.Env = append(os.Environ(), "RDT_TEST_HISTORY_CRASH="+stage, "RDT_TEST_HISTORY_PROJECT="+project)
			output, err := child.CombinedOutput()
			if child.ProcessState == nil || child.ProcessState.ExitCode() != 23 {
				t.Fatalf("unexpected child exit: %v, %s", err, output)
			}
			if stage == "external-writer" {
				writeFixture(t, filepath.Join(project, target), string(after))
			}
			result, err := History(project)
			if err != nil || len(result.Entries) != 1 {
				t.Fatalf("recovered history: %+v, %v", result, err)
			}
			want := history.Interrupted
			if stage == "published" || stage == "undo-published" {
				want = history.Committed
			}
			if got := result.Entries[0].Status; got != want {
				t.Fatalf("recovered status %q, want %q", got, want)
			}
		})
	}
}

func TestHistoryFinalizationFailureKeepsAppliedStatus(t *testing.T) {
	project := t.TempDir()
	paths := ComposeFiles{Output: filepath.Join(project, "compose.yaml")}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	journal, err := history.Open(root, true)
	if err != nil {
		t.Fatal(err)
	}
	dir := journal.Directory
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "history.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fail_finish BEFORE UPDATE OF status ON operations
		BEGIN SELECT RAISE(FAIL, 'test finalization failure'); END`); err != nil {
		t.Fatal(err)
	}
	change, err := Run(paths, "redis", "", nil, Options{}, false)
	if change.Status != Applied || err == nil || !strings.Contains(err.Error(), "changes applied") {
		t.Fatalf("unexpected apply result: %+v, %v", change, err)
	}
	current, err := os.ReadFile(paths.Output)
	if err != nil || !bytes.Contains(current, []byte("redis")) {
		t.Fatalf("missing applied Compose: %s, %v", current, err)
	}
	if _, err := db.Exec("DROP TRIGGER fail_finish"); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(paths.Output, filepath.Join(project, "linked.yaml")); err != nil {
		t.Logf("cannot verify recovery after hardlink creation on this filesystem: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(paths.Output, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(paths.Output); errors.Is(err, os.ErrPermission) {
			if _, err := History(project); !errors.Is(err, os.ErrPermission) {
				t.Fatalf("want recoverable history read error, got %v", err)
			}
			var status string
			if err := db.QueryRow("SELECT status FROM operations").Scan(&status); err != nil || status != string(history.Pending) {
				t.Fatalf("transient read changed pending status to %q: %v", status, err)
			}
		}
		if err := os.Chmod(paths.Output, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	result, err := History(project)
	if err != nil || len(result.Entries) != 1 || result.Entries[0].Status != history.Committed {
		t.Fatalf("recovered history: %+v, %v", result, err)
	}
}
