package testdir

import (
	"errors"
	"golang.org/x/sys/windows"
	"path/filepath"
)

// readOnlyFilesystem identifies write-protected volumes as unsuitable for test homes.
func readOnlyFilesystem(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }

// profileTemp finds the account's Temp independently of a sandbox's redirected TEMP.
func profileTemp() (string, error) {
	profile, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(profile, "AppData", "Local", "Temp"), nil
}
