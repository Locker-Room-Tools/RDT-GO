package history

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectHistory(t *testing.T) {
	root := testRoot(t)
	missing := Inspect(root)
	if missing.Status != InspectionMissing {
		t.Fatalf("missing journal: %+v", missing)
	}
	if _, err := os.Stat(missing.Directory); !os.IsNotExist(err) {
		t.Fatalf("inspection created missing state: %v", err)
	}

	j, err := Open(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if ready := Inspect(root); ready.Status != InspectionReady {
		t.Fatalf("ready journal: %+v", ready)
	}
	if locked, err := j.Lock(true); err != nil || !locked {
		t.Fatalf("lock journal: %t, %v", locked, err)
	}
	if busy := Inspect(root); busy.Status != "busy" {
		t.Fatalf("locked journal: %+v", busy)
	}
	if _, err := j.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(j.Directory, "history.sqlite3")
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if incompatible := Inspect(root); incompatible.Status != "incompatible" {
		t.Fatalf("incompatible journal: %+v", incompatible)
	}
	if after, err := os.ReadFile(dbPath); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("inspection changed incompatible state: %v", err)
	}
	if err := os.WriteFile(dbPath+"-journal", []byte("preserve this file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if transaction := Inspect(root); transaction.Status != "transaction_files" {
		t.Fatalf("journal with transaction files: %+v", transaction)
	}
	if data, err := os.ReadFile(dbPath + "-journal"); err != nil || string(data) != "preserve this file" {
		t.Fatalf("inspection changed a transaction file: %v", err)
	}
}

func TestInspectHistoryReportsUnreadableAndIncompleteState(t *testing.T) {
	root := testRoot(t)
	missing := Inspect(root)
	if err := os.MkdirAll(missing.Directory, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(missing.Directory, "history.sqlite3")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if incomplete := Inspect(root); incomplete.Status != "incomplete" {
		t.Fatalf("incomplete journal: %+v", incomplete)
	}
	keyPath := filepath.Join(missing.Directory, "fingerprint.key")
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("inspection created a missing key: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.WriteFile(keyPath, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dbPath, 0); err != nil {
		t.Fatal(err)
	}
	if unreadable := Inspect(root); unreadable.Status != "unsafe_permissions" {
		t.Fatalf("unreadable journal: %+v", unreadable)
	}
}
