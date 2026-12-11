package testdir

import (
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// readOnlyFilesystem identifies write-protected volumes as unsuitable for test homes.
func readOnlyFilesystem(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }

// processAlive reports whether a process with this ID is running. One that cannot be
// opened for another reason than not existing counts as running.
func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, 0)
	return err != nil || event == uint32(windows.WAIT_TIMEOUT)
}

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
