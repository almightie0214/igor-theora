package sandbox_test

import (
	"errors"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	finishedCommand = "echo finished & exit /b 7"
	stateKeys       = "USERPROFILE HOME APPDATA LOCALAPPDATA TEMP TMP"
)

func checkGone(t *testing.T, pid uint32) {
	t.Helper()
	// The host cannot open handles to the sandbox account's processes.
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			t.Fatal(err)
		}
		var entry windows.ProcessEntry32
		entry.Size = uint32(unsafe.Sizeof(entry))
		for err = windows.Process32First(snap, &entry); err == nil && entry.ProcessID != pid; err = windows.Process32Next(snap, &entry) {
		}
		windows.CloseHandle(snap)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("child %d still running", pid)
}
