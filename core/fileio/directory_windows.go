package fileio

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func SandboxUserSID() (*windows.SID, error) {
	computer, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	sid, _, _, err := windows.LookupSID("", computer+`\theora-sandbox`)
	return sid, err
}

// Protect new directories from inherited grants. Pin the owner to the
// user even if the token's default owner is a group.
func privateDirectorySecurity(workspace bool) (*windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := user.User.Sid.String()
	sddl := "O:" + sid + "D:P(A;OICI;FA;;;" + sid + ")(A;OICI;FA;;;SY)"
	if workspace {
		// Build tools open each ancestor for generic read. Never propagate
		// this permission to the worktree, caches or private temp folders.
		reader, err := SandboxUserSID()
		if err == nil {
			sddl += "(A;;GRGX;;;" + reader.String() + ")"
		} else if !errors.Is(err, windows.ERROR_NONE_MAPPED) {
			return nil, err
		}
	}
	return windows.SecurityDescriptorFromString(sddl)
}

// createPrivateDirectory installs a protected DACL before the directory becomes visible.
func createPrivateDirectory(dir string, workspace bool) error {
	sd, err := privateDirectorySecurity(workspace)
	if err != nil {
		return &os.PathError{Op: "directory security", Path: dir, Err: err}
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

// CreatePrivateDirectoryAt creates one child exclusively under an open
// root. Like os.Root.Mkdir, use FILE_CREATE relative to the directory
// handle, but supply the security descriptor at creation time.
func CreatePrivateDirectoryAt(parent *os.Root, name string) error {
	if !filepath.IsLocal(name) || name == "." || filepath.Base(name) != name {
		return os.ErrInvalid
	}
	dir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	child, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return err
	}
	sd, err := privateDirectorySecurity(false)
	if err != nil {
		return err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(dir.Fd()), ObjectName: child,
		Attributes: windows.OBJ_CASE_INSENSITIVE, SecurityDescriptor: sd,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, windows.FILE_GENERIC_READ, &attrs, &status, nil,
		windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE, 0, 0)
	if err != nil {
		if code, ok := errors.AsType[windows.NTStatus](err); ok {
			err = code.Errno()
		}
		return &os.PathError{Op: "create private directory", Path: filepath.Join(parent.Name(), name), Err: err}
	}
	return windows.CloseHandle(handle)
}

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
