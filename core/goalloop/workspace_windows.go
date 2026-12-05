package goalloop

import (
	"crypto/rand"
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Git stats every ancestor when locking a ref. Keep only the checkout and
// tool caches outside the private profile. A protected DACL at creation keeps
// other users from reading the copy before or after srt's temporary grants.
func workspaceDir(root string) (string, error) {
	if root == "" {
		dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
		if err != nil {
			return "", err
		}
		root = dir
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	// Authenticated users may stat this one directory, without listing it.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;;0x80;;;AU)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	dir := filepath.Join(root, "theora-work-"+rand.Text())
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	if err := windows.CreateDirectory(path, &sa); err != nil {
		return "", fmt.Errorf("create private workspace %q: %w", dir, err)
	}
	return dir, nil
}
