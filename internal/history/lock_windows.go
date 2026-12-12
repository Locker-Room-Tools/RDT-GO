package history

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func (j *Journal) Lock(try bool) (bool, error) {
	return j.lock(try, true)
}

func (j *Journal) lock(try, exclusive bool) (bool, error) {
	if j.keyFile == nil {
		return false, nil
	}
	var flags uint32
	if exclusive {
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if try {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	handle := windows.Handle(j.keyFile.Fd())
	offset := windows.Overlapped{Offset: 32}
	err := windows.LockFileEx(handle, flags, 0, 1, 0, &offset)
	if !try && errors.Is(err, windows.ERROR_IO_PENDING) {
		var transferred uint32
		err = windows.GetOverlappedResult(handle, &offset, &transferred, true)
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

func fileIdentity(file *os.File) (string, uint64, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x:%x:%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), uint64(info.NumberOfLinks), nil
}
