package main_test

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

// Windows cannot open a notification event when a mutex already owns its name.
func consoleBlockNotification(t *testing.T, home, _ string) string {
	t.Helper()
	key := sha256.Sum256([]byte(fileio.NormalizedPath(home)))
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\theora-store-%x", key[:6]))
	if err != nil {
		t.Fatal(err)
	}
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(mutex); err != nil {
			t.Error(err)
		}
	})
	return windows.ERROR_INVALID_HANDLE.Error()
}
