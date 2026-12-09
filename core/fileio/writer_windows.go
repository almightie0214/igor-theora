package fileio

import (
	"errors"
	"golang.org/x/sys/windows"
)

func writerGone(pid int) (bool, error) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	state, err := windows.WaitForSingleObject(h, 0)
	return state == windows.WAIT_OBJECT_0, errors.Join(err, windows.CloseHandle(h))
}
