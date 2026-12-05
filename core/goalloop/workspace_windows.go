package goalloop

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Git stats every ancestor when locking a ref. Keep only the checkout and
// tool caches outside the private profile. A protected DACL at creation keeps
// other users from reading the copy before or after srt's temporary grants.
func workspaceDir(repo, root string) (string, error) {
	if root == "" {
		root = filepath.VolumeName(repo) + `\`
	}
	parent := filepath.Join(root, "theora-work")
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("workspace %s: %w", parent, err)
	}
	full := "D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)"
	// Other users may stat the shared parent and create their own workspace.
	if err := createDirectory(parent, full+"(A;;0x84;;;AU)"); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		info, err := os.Lstat(parent)
		if err != nil {
			return "", err
		}
		if info.Mode().Type() != os.ModeDir {
			return "", fmt.Errorf("workspace parent %s must be a directory", parent)
		}
	}
	dir := filepath.Join(parent, rand.Text())
	// Authenticated users may stat this directory, without listing it.
	return dir, createDirectory(dir, full+"(A;;0x80;;;AU)")
}

func createDirectory(dir, dacl string) error {
	sd, err := windows.SecurityDescriptorFromString(dacl)
	if err != nil {
		return &os.PathError{Op: "workspace DACL", Path: dir, Err: err}
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	path, err := windows.UTF16PtrFromString(dir)
	if err == nil {
		err = windows.CreateDirectory(path, &sa)
	}
	if err != nil {
		return &os.PathError{Op: "create workspace directory", Path: dir, Err: err}
	}
	return nil
}
