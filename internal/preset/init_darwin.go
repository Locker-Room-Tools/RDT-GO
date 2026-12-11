package preset

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameStarterNoReplace(from *os.File, name string, to *os.File, id string) error {
	return unix.RenameatxNp(int(from.Fd()), name, int(to.Fd()), id, unix.RENAME_EXCL)
}
