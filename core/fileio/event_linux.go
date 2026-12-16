package fileio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// NormalizedPath preserves case and literal backslashes on Linux.
func NormalizedPath(path string) string { return filepath.Clean(path) }

// Event is a FIFO in the protected data directory. The kernel discards queued
// bytes once the last user closes it, even when that process crashes.
type Event struct {
	f         *os.File
	exclusive bool
}

func eventPath(home, purpose, task string) string {
	key := sha256.Sum256([]byte(purpose + "\x00" + task))
	return filepath.Join(home, "data", fmt.Sprintf("event-%x", key[:16]))
}

func RemoveEvent(home, purpose, task string) error {
	err := os.Remove(eventPath(home, purpose, task))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func CreateEvent(home, purpose, task string, exclusive bool) (*Event, error) {
	path := eventPath(home, purpose, task)
	if err := unix.Mkfifo(path, 0600); err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, &os.PathError{Op: "mkfifo", Path: path, Err: err}
	}
	return openFIFO(path, unix.O_RDWR, exclusive)
}

func OpenEventSender(home, purpose, task string) (*Event, error) {
	event, err := openFIFO(eventPath(home, purpose, task), unix.O_WRONLY, false)
	if errors.Is(err, unix.ENXIO) || errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return event, err
}

func openFIFO(path string, flags int, exclusive bool) (*Event, error) {
	fd, err := unix.Open(path, flags|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open FIFO", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err == nil && info.Mode().Type() != os.ModeNamedPipe {
		err = fmt.Errorf("expected FIFO: %s", path)
	}
	if err == nil && exclusive {
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if errors.Is(err, unix.EWOULDBLOCK) {
			err = os.ErrExist
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Event{f: f, exclusive: exclusive}, nil
}

func (e *Event) Close() error {
	// A concurrent fork can hold a copy until exec, even with O_CLOEXEC.
	// Release our flock now so the next run need not wait for the last copy.
	if e.exclusive {
		return errors.Join(unlockFile(e.f), e.f.Close())
	}
	return e.f.Close()
}

func (e *Event) Signal() error {
	// A full pipe already has a pending wakeup. Never block a DB writer.
	raw, err := e.f.SyscallConn()
	if err != nil {
		return err
	}
	var writeErr error
	err = raw.Control(func(fd uintptr) {
		for {
			_, writeErr = unix.Write(int(fd), []byte{1})
			if writeErr != unix.EINTR {
				break
			}
		}
	})
	// EPIPE: the receiver ended after this sender opened. It records its own end, and the
	// Windows event cannot observe this either, so the signal counts as sent.
	if errors.Is(writeErr, unix.EAGAIN) || errors.Is(writeErr, unix.EPIPE) {
		writeErr = nil
	}
	return errors.Join(err, writeErr)
}

// Wait has one reader at a time, as with the auto-reset Windows event.
func (e *Event) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		e.f.SetReadDeadline(time.Now())
	})
	var buf [4096]byte
	_, err := e.f.Read(buf[:])
	if !stop() {
		<-done
		e.f.SetReadDeadline(time.Time{})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
