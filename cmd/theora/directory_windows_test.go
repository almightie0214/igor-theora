package main_test

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func watchDirectory(dir string) (func(time.Duration) error, func() error, error) {
	h, err := windows.FindFirstChangeNotification(dir, true, windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_FILE_NAME)
	if err != nil {
		return nil, nil, err
	}
	next := func(idle time.Duration) error {
		result, err := windows.WaitForSingleObject(h, uint32(idle.Milliseconds()))
		if err != nil {
			return err
		}
		if result == uint32(windows.WAIT_TIMEOUT) {
			return os.ErrDeadlineExceeded
		}
		// Re-arm before the caller reads the directory again.
		return windows.FindNextChangeNotification(h)
	}
	return next, func() error { return windows.FindCloseChangeNotification(h) }, nil
}
