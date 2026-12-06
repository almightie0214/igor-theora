package fileio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// NormalizedPath identifies an absolute Windows path without resolving links.
func NormalizedPath(abs string) string {
	return strings.TrimRight(strings.ToLower(filepath.FromSlash(filepath.Clean(abs))), "\\")
}

// EventName scopes kernel objects to the same normalized Windows home.
func EventName(home, purpose, task string) (*uint16, error) {
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(NormalizedPath(abs)))
	name := fmt.Sprintf("Local\\theora-%s-%x", purpose, key[:6])
	if task != "" {
		id := sha256.Sum256([]byte(task))
		name += fmt.Sprintf("-%x", id[:6])
	}
	return windows.UTF16PtrFromString(name)
}

func WaitEvent(ctx context.Context, event windows.Handle) error {
	canceled, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(canceled)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); windows.SetEvent(canceled) })
	defer func() {
		if !stop() {
			<-done
		}
	}()
	_, err = windows.WaitForMultipleObjects([]windows.Handle{canceled, event}, false, windows.INFINITE)
	if err != nil {
		return err
	}
	return ctx.Err()
}
