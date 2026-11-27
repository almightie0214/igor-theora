package fileio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const lockPollInterval = 50 * time.Millisecond

// LockFile waits until the OS file lock at path is acquired or ctx ends.
// Polling interval: 50ms, unbounded until ctx cancellation.
func LockFile(ctx context.Context, path string) (func() error, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		release, acquired, err := TryLockFile(path)
		if err != nil || acquired {
			return release, err
		}
		timer := time.NewTimer(lockPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// TryLockFile attempts a non-blocking exclusive OS file lock at path.
// A dead owner's OS lock dies with the process; the file stays on disk so owners never split between two files.
func TryLockFile(path string) (release func() error, acquired bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, false, err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	acquired, err = tryLockFile(lock)
	if err != nil || !acquired {
		return nil, false, errors.Join(err, lock.Close())
	}
	return func() error { return errors.Join(unlockFile(lock), lock.Close()) }, true, nil
}
