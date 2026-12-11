package preset

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func renameStarterNoReplace(from *os.File, name string, to *os.File, id string) error {
	oldName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return err
	}
	newName, err := windows.UTF16FromString(id)
	if err != nil {
		return err
	}

	// FILE_RENAME_INFORMATION carries a name relative to the catalog handle.
	// The zero ReplaceIfExists field makes publication exclusive.
	var rename struct {
		ReplaceIfExists uint32
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [256]uint16
	}
	if len(newName) > len(rename.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	rename.RootDirectory = windows.Handle(to.Fd())
	rename.FileNameLength = uint32((len(newName) - 1) * 2)
	copy(rename.FileName[:], newName)

	attributes := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(from.Fd()),
		ObjectName:    oldName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	if err := windows.NtCreateFile(&handle, windows.DELETE|windows.SYNCHRONIZE, &attributes, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0); err != nil {
		return renameWindowsError(err)
	}
	defer windows.CloseHandle(handle)
	err = windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&rename)), uint32(unsafe.Sizeof(rename)), windows.FileRenameInformation)
	return renameWindowsError(err)
}

func renameWindowsError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
