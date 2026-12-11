package history

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func testRoot(t *testing.T) *os.Root {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func TestConcurrentJournalAndRetention(t *testing.T) {
	root := testRoot(t)
	const workers = 6
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			j, err := Open(root, true)
			if err != nil {
				t.Error(err)
				return
			}
			defer j.Close()
			for range retain/workers + 1 {
				e := Entry{Operation: Add, Target: "compose.yaml", FileCount: 1, Reversible: true}
				e.After = j.Fingerprint(e.Target, []byte("services: {}\n"), true)
				if err := j.Begin(&e); err != nil {
					t.Error(err)
					return
				}
				if err := j.Finish(e.ID, Committed); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	group.Wait()
	j, err := Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	entries, err := j.Entries()
	if err != nil || len(entries) != retain {
		t.Fatalf("entries got %d: %v", len(entries), err)
	}
	for i, entry := range entries {
		if entry.Status != Committed || (i != 0 && entries[i-1].ID <= entry.ID) {
			t.Fatalf("incorrect order or status: %v", entry)
		}
	}
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]os.FileMode{
			j.Directory: 0o700, filepath.Join(j.Directory, "history.sqlite3"): 0o600, filepath.Join(j.Directory, "fingerprint.key"): 0o600,
		} {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("unexpected permissions for %s: %v, %v", path, info, err)
			}
		}
	}
}

func TestJournalMigrationAndTamperDetection(t *testing.T) {
	root := testRoot(t)
	location, err := Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(location.Directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(location.Directory, "history.sqlite3"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := Open(root, true)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := j.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("expected migration to %d, got %d: %v", schemaVersion, version, err)
	}
	e := Entry{Operation: Add, Target: "compose.yaml", FileCount: 1, Reversible: true}
	if err := j.Begin(&e); err != nil {
		t.Fatal(err)
	}
	if _, err := j.db.Exec("UPDATE operations SET target = 'other.yaml' WHERE id = ?", e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Entries(); err == nil || !strings.Contains(err.Error(), "invalid history record") {
		t.Fatalf("tampered record accepted: %v", err)
	}
	if _, err := j.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root, true); err == nil || !strings.Contains(err.Error(), "unsupported history schema version 999") {
		t.Fatalf("unknown schema was accepted: %v", err)
	}
}
