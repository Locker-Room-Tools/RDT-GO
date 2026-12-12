package history

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const (
	InspectionReady   = "ready"
	InspectionMissing = "missing"
)

type Inspection struct {
	Directory string
	Status    string
	Guidance  string
	Entries   []Entry
}

// Inspect reads existing state without initialization, migration, or recovery.
func Inspect(root *os.Root) Inspection {
	dir, err := journalDirectory(root)
	if err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check access to the project and user state directories."}
	}
	result := inspectJournal(dir)
	result.Directory = dir
	return result
}

func inspectJournal(dir string) Inspection {
	for _, path := range journalDirectories(dir) {
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return Inspection{Status: InspectionMissing}
		case err != nil:
			return Inspection{Status: "unavailable", Guidance: "Check access to the history directory and its parents."}
		case !info.IsDir() || !privatePermissions(info):
			return Inspection{Status: "unsafe_permissions", Guidance: "Use private history directories and replace symlinked state paths with real directories."}
		case runtime.GOOS != "windows" && info.Mode().Perm()&0o700 != 0o700:
			return Inspection{Status: "unsafe_permissions", Guidance: "Restore owner read, write, and search permissions on the history directories."}
		}
	}

	dbPath := filepath.Join(dir, "history.sqlite3")
	keyPath := filepath.Join(dir, "fingerprint.key")
	dbInfo, dbErr := os.Lstat(dbPath)
	keyInfo, keyErr := os.Lstat(keyPath)
	dbMissing, keyMissing := errors.Is(dbErr, os.ErrNotExist), errors.Is(keyErr, os.ErrNotExist)
	switch {
	case dbMissing && keyMissing:
		return Inspection{Status: InspectionMissing}
	case dbErr != nil && !dbMissing || keyErr != nil && !keyMissing:
		return Inspection{Status: "unavailable", Guidance: "Check access to history.sqlite3 and fingerprint.key."}
	case dbMissing || keyMissing:
		return Inspection{Status: "incomplete", Guidance: "Preserve the history directory and restore history.sqlite3 and fingerprint.key from the same backup."}
	}
	for _, info := range []os.FileInfo{dbInfo, keyInfo} {
		if !info.Mode().IsRegular() || !privatePermissions(info) {
			return Inspection{Status: "unsafe_permissions", Guidance: "Check that history.sqlite3 and fingerprint.key are private regular files."}
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o600 != 0o600 {
			return Inspection{Status: "unsafe_permissions", Guidance: "Restore owner read and write permissions on history.sqlite3 and fingerprint.key."}
		}
	}
	key, err := os.Open(keyPath)
	if err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check access to fingerprint.key."}
	}
	j := &Journal{keyFile: key, key: make([]byte, sha256.Size)}
	defer j.Close()
	available, err := j.lock(true, false)
	if err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check whether the history filesystem supports file locking."}
	}
	if !available {
		return Inspection{Status: "busy", Guidance: "Another RDT command holds the history lock. Check again after it exits."}
	}
	// SQLite can create or update transaction files in read-only WAL mode.
	// Inspect only the main file with immutable mode, and stop if sidecars exist.
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Lstat(dbPath + suffix); err == nil {
			return Inspection{Status: "transaction_files", Guidance: "Preserve the SQLite transaction files. Check for active writers before following the history recovery guide."}
		} else if !errors.Is(err, os.ErrNotExist) {
			return Inspection{Status: "unavailable", Guidance: "Check access to the history transaction files."}
		}
	}
	if keyInfo.Size() != sha256.Size {
		return Inspection{Status: "incompatible", Guidance: "Preserve the history directory and restore the original fingerprint.key."}
	}
	if _, err := io.ReadFull(key, j.key); err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check access to fingerprint.key and preserve it for recovery."}
	}
	j.db, err = openDatabase(dbPath, "mode=ro&immutable=1")
	if err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check access to history.sqlite3."}
	}
	var version int
	if err := j.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return Inspection{Status: "unavailable", Guidance: "Check access to history.sqlite3 and preserve it for recovery."}
	}
	if !supportedSchema(version) {
		return Inspection{Status: "incompatible", Guidance: "Use an RDT version that supports this history schema, or restore a compatible backup."}
	}
	entries, err := j.Entries()
	if err != nil {
		return Inspection{Status: "incompatible", Guidance: "The journal records could not be verified. Preserve the journal and its key for recovery."}
	}
	return Inspection{Status: InspectionReady, Entries: entries}
}
