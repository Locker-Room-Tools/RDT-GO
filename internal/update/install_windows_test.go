package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPruneBackupsRetriesLockedExecutable(t *testing.T) {
	dir := t.TempDir()
	oldBackup := filepath.Join(dir, backupPrefix+"100")
	latest := filepath.Join(dir, backupPrefix+"200")
	for _, path := range []string{oldBackup, latest} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	locked := filepath.Join(oldBackup, "rdt.exe")
	companion := filepath.Join(oldBackup, "rdt-grpc.exe")
	retained := filepath.Join(latest, "rdt.exe")
	writeTestFile(t, locked, []byte("old executable"))
	writeTestFile(t, companion, []byte("old companion"))
	writeTestFile(t, retained, []byte("latest backup"))

	t.Run("sharing lock", func(t *testing.T) {
		path, err := windows.UTF16PtrFromString(locked)
		if err != nil {
			t.Fatal(err)
		}
		handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
			nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := windows.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		})
		if err := pruneBackups(dir, latest, "windows"); err == nil || !strings.Contains(err.Error(), filepath.Base(oldBackup)) {
			t.Fatalf("cleanup error = %v", err)
		}
		checkFile(t, locked, "old executable")
		checkMissing(t, companion)
		checkFile(t, retained, "latest backup")
	})

	if err := pruneBackups(dir, latest, "windows"); err != nil {
		t.Fatal(err)
	}
	checkMissing(t, oldBackup)
	checkFile(t, retained, "latest backup")
}
