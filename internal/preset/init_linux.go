package preset

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameStarterNoReplace(from *os.File, name string, to *os.File, id string) error {
	return unix.Renameat2(int(from.Fd()), name, int(to.Fd()), id, unix.RENAME_NOREPLACE)
}

func removeStarterDirectory(parent *os.File, name string, _ os.FileInfo) error {
	return unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR)
}
