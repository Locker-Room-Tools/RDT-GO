//go:build !windows

package history

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Lock holds the per-project journal lock until Close. The OS releases it
// if the process exits between publishing the project file and finalizing SQLite.
func (j *Journal) Lock(try bool) (bool, error) {
	return j.lock(try, true)
}

func (j *Journal) lock(try, exclusive bool) (bool, error) {
	if j.keyFile == nil {
		return false, nil
	}
	flags := unix.LOCK_SH
	if exclusive {
		flags = unix.LOCK_EX
	}
	if try {
		flags |= unix.LOCK_NB
	}
	err := unix.Flock(int(j.keyFile.Fd()), flags)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func fileIdentity(file *os.File) (string, uint64, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x:%x", stat.Dev, stat.Ino), uint64(stat.Nlink), nil
}
