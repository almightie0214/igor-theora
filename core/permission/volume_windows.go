package permission

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func remoteVolume(name string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(name) + "\\")
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOTE
}
