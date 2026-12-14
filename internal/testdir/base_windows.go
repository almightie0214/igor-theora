package testdir

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
// or a test panics. Only the console's cleanup process explicitly breaks away.
// The console fixture waits for that process separately.
func endChildrenWithProcess() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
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

// Map only the reserved "drive" child. Its name survives a killed process
// until the owner lock is acquired by the next test sweep.
func Drive(t *testing.T, base string) string {
	t.Helper()
	dir := filepath.Join(base, "drive")
	for letter := 'Z'; letter >= 'D'; letter-- {
		name := string(letter) + ":"
		if exec.Command("subst.exe", name, dir).Run() == nil {
			return name + `\`
		}
	}
	t.Fatalf("cannot map a temporary drive for %s", dir)
	return ""
}

func releaseDrive(base string) error {
	dir := filepath.Join(base, "drive")
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	target := `\??\` + dir
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return err
	}
	var buf [32768]uint16
	for letter := 'D'; letter <= 'Z'; letter++ {
		if drives&(1<<(letter-'A')) == 0 {
			continue
		}
		name := windows.StringToUTF16Ptr(string(letter) + ":")
		if _, err = windows.QueryDosDevice(name, &buf[0], uint32(len(buf))); err != nil {
			if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				continue
			}
			return fmt.Errorf("query %c: for %s: %w", letter, base, err)
		}
		if actual := windows.UTF16ToString(buf[:]); strings.EqualFold(actual, target) {
			const flags = windows.DDD_REMOVE_DEFINITION | windows.DDD_EXACT_MATCH_ON_REMOVE | windows.DDD_RAW_TARGET_PATH
			if err := windows.DefineDosDevice(flags, name, windows.StringToUTF16Ptr(actual)); err != nil {
				return fmt.Errorf("release %c: %s: %w", letter, base, err)
			}
		}
	}
	return nil
}
