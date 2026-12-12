//go:build !darwin && !linux

package add

import (
	"os"
	"runtime"
)

func doctorDirectoryAccessible(_ *os.Root, mode os.FileMode) bool {
	return runtime.GOOS == "windows" || (mode&0o444 != 0 && mode&0o222 != 0 && mode&0o111 != 0)
}
