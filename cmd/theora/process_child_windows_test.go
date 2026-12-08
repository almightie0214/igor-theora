package main_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

func runPID(t *testing.T, parent int) int {
	t.Helper()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := windows.CloseHandle(snap); err != nil {
			t.Error(err)
		}
	}()
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if int(item.ParentProcessID) == parent && windows.UTF16ToString(item.ExeFile[:]) == filepath.Base(binaryPath("model-theora")) {
			return int(item.ProcessID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		t.Fatal(err)
	}
	return 0
}

func waitHandle(handle uintptr) error {
	_, err := windows.WaitForSingleObject(windows.Handle(handle), windows.INFINITE)
	return err
}

func processForgetLockedGrants(home, repo string) error {
	return sandbox.ForgetUnder(context.Background(), home, repo)
}

// KILL_ON_JOB_CLOSE in the product starts terminating workers when the console dies.
// The parent process handle can signal before those workers release their directories.
// This outer job observes their actual exit, including descendants of nested worker jobs.
func trackConsole(t *testing.T, console *os.Process) func() {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(job); err != nil {
			t.Error(err)
		}
	})
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(port); err != nil {
			t.Error(err)
		}
	})
	association := struct {
		Key  uintptr
		Port windows.Handle
	}{Port: port}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation, uintptr(unsafe.Pointer(&association)), uint32(unsafe.Sizeof(association))); err != nil {
		t.Fatal(err)
	}
	var assignErr error
	err = console.WithHandle(func(h uintptr) { assignErr = windows.AssignProcessToJobObject(job, windows.Handle(h)) })
	if err := errors.Join(err, assignErr); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		const activeProcessZero = 4 // JOB_OBJECT_MSG_ACTIVE_PROCESS_ZERO
		for {
			var msg uint32
			var key uintptr
			var pid *windows.Overlapped
			if err := windows.GetQueuedCompletionStatus(port, &msg, &key, &pid, 30000); err != nil {
				t.Errorf("waiting for console %d and its children to exit: %v", console.Pid, err)
				return
			}
			if msg == activeProcessZero {
				return
			}
		}
	}
}
