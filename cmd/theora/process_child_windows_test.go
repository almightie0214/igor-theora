package main_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

func processRunPID(t *testing.T, parent int) int {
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

func processWaitHandle(handle uintptr) error {
	_, err := windows.WaitForSingleObject(windows.Handle(handle), windows.INFINITE)
	return err
}

func processForgetLockedGrants(home, repo string) error {
	return sandbox.ForgetUnder(context.Background(), home, repo)
}
