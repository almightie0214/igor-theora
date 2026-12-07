package main_test

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

func blockStoreNotification(t *testing.T, home string) {
	t.Helper()
	name, err := fileio.EventName(home, "store", "")
	if err != nil {
		t.Fatal(err)
	}
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(mutex) })
}
