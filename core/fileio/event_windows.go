package fileio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// NormalizedPath identifies an absolute Windows path without resolving links.
func NormalizedPath(abs string) string {
	return strings.TrimRight(strings.ToLower(filepath.FromSlash(filepath.Clean(abs))), "\\")
}

// eventName scopes kernel objects to the same normalized Windows home.
func eventName(home, purpose, task string) (*uint16, error) {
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

type Event struct{ handle windows.Handle }

// Windows drops the named kernel event with its final handle.
func RemoveEvent(home, purpose, task string) error { return nil }

func CreateEvent(home, purpose, task string, exclusive bool) (*Event, error) {
	name, err := eventName(home, purpose, task)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if exclusive {
			windows.CloseHandle(h)
			return nil, os.ErrExist
		}
		err = nil
	}
	if err != nil {
		return nil, err
	}
	return &Event{h}, nil
}

func OpenEventSender(home, purpose, task string) (*Event, error) {
	name, err := eventName(home, purpose, task)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Event{h}, nil
}

func (e *Event) Close() error  { return windows.CloseHandle(e.handle) }
func (e *Event) Signal() error { return windows.SetEvent(e.handle) }

func (e *Event) Wait(ctx context.Context) error {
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
	_, err = windows.WaitForMultipleObjects([]windows.Handle{canceled, e.handle}, false, windows.INFINITE)
	if err != nil {
		return err
	}
	return ctx.Err()
}
