package testdir

import (
	"errors"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// readOnlyFilesystem identifies write-protected volumes as unsuitable for test homes.
func readOnlyFilesystem(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }

// Keep the normal inherited permissions on the profile itself. An elevated
// runner can have the Administrators group as its default owner.
func createProfile(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + user.User.Sid.String())
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return windows.CreateDirectory(name, &sa)
}

// profileTemp finds the account's Temp independently of a sandbox's redirected TEMP.
func profileTemp() (string, error) {
	profile, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(profile, "AppData", "Local", "Temp"), nil
}

// endChildrenWithProcess puts this test process in a job that ends every process it
// starts, with their descendants, when the test process ends, also when it is killed
// or a test panics: the OS then closes the job's only handle. Theora starts no process
// that breaks away from its job, so the whole tree the tests start stays inside.
func endChildrenWithProcess() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return errors.Join(err, windows.CloseHandle(job))
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		return errors.Join(err, windows.CloseHandle(job))
	}
	return nil
}

// Windows refuses to remove a directory another process holds, and the console fixture
// already waits for the console's whole process tree through a job object.
func waitHomeProcesses(*testing.T, string) {}
