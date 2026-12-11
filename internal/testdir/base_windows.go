package testdir

import (
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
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

// Windows refuses to remove a directory another process holds, and the console fixture
// already waits for the console's whole process tree through a job object.
func waitHomeProcesses(*testing.T, string) {}
