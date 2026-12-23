package fileio

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Open relative to the repository handle without reparsing any component,
// including one concurrently replaced by a symlink or junction after listing.
func OpenLocal(source *os.File, name string, directory bool) (*os.File, error) {
	kind := uint32(windows.FILE_NON_DIRECTORY_FILE)
	if directory {
		kind = windows.FILE_DIRECTORY_FILE
	}
	objectName, err := windows.NewNTUnicodeString(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(source.Fd()), ObjectName: objectName, Attributes: windows.OBJ_DONT_REPARSE}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, windows.FILE_GENERIC_READ, &attrs, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		kind|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if status, ok := err.(windows.NTStatus); ok {
		// errors.Is knows a missing file by its Win32 number only.
		err = status.Errno()
	}
	if err != nil {
		return nil, &os.PathError{Op: "open local entry", Path: name, Err: err}
	}
	return os.NewFile(uintptr(handle), filepath.Join(source.Name(), name)), nil
}
