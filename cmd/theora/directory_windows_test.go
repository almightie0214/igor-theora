package main_test

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func watchDirectory(dir string, removing []string) (func(time.Duration) error, func() error, error) {
	filter := uint32(windows.FILE_NOTIFY_CHANGE_DIR_NAME)
	if len(removing) > 0 {
		filter |= windows.FILE_NOTIFY_CHANGE_FILE_NAME
	}
	h, err := windows.FindFirstChangeNotification(dir, len(removing) > 0, filter)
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
