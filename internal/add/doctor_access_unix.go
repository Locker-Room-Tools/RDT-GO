//go:build darwin || linux

package add

import (
	"os"

	"golang.org/x/sys/unix"
)

func doctorDirectoryAccessible(root *os.Root, _ os.FileMode) bool {
	dir, err := root.Open(".")
	if err != nil {
		return false
	}
	defer dir.Close()

	const readWriteSearch = 0o7 // R_OK | W_OK | X_OK
	return unix.Faccessat(int(dir.Fd()), ".", readWriteSearch, unix.AT_EACCESS) == nil
}
