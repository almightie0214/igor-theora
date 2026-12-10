package fileio

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// CreateDirectory installs a protected DACL before the directory becomes visible.
// extra contains any additional ACEs needed on a workspace or its parent.
func CreateDirectory(dir, extra string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return &os.PathError{Op: "directory owner", Path: dir, Err: err}
	}
	dacl := "D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)" + extra
	sd, err := windows.SecurityDescriptorFromString(dacl)
	if err != nil {
		return &os.PathError{Op: "directory DACL", Path: dir, Err: err}
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	path, err := windows.UTF16PtrFromString(dir)
	if err == nil {
		err = windows.CreateDirectory(path, &sa)
	}
	if err != nil {
		return &os.PathError{Op: "create directory", Path: dir, Err: err}
	}
	return nil
}

func createPrivateDirectory(dir string) error { return CreateDirectory(dir, "") }

// Git for Windows traverses mount points but records symbolic links as links.
func IsJunction(parent string, entry os.DirEntry) (bool, error) {
	if entry.Type()&(os.ModeIrregular|os.ModeSymlink) == 0 {
		return false, nil
	}
	path := filepath.Join(parent, entry.Name())
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(p, &data)
	if err != nil {
		return false, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	return data.Reserved0 == windows.IO_REPARSE_TAG_MOUNT_POINT, windows.FindClose(h)
}
