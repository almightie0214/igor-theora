package fileio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// TryLockFile attempts a non-blocking exclusive OS file lock at path.
// A dead owner's OS lock dies with the process; the file stays on disk so owners never split between two files.
func TryLockFile(path string) (release func() error, acquired bool, err error) {
	return tryPathLock(path, true)
}

// TrySharedLockFile joins other readers unless an exclusive owner is active.
func TrySharedLockFile(path string) (func() error, bool, error) {
	return tryPathLock(path, false)
}

// LockFile waits for a shared or exclusive lock until ctx ends.
func LockFile(ctx context.Context, path string, exclusive bool) (func() error, error) {
	for {
		release, ok, err := tryPathLock(path, exclusive)
		if ok || err != nil {
			return release, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
func tryPathLock(path string, exclusive bool) (release func() error, acquired bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, false, err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	acquired, err = tryLockFile(lock, exclusive)
	if err != nil || !acquired {
		return nil, false, errors.Join(err, lock.Close())
	}
	return func() error { return errors.Join(unlockFile(lock), lock.Close()) }, true, nil
}
