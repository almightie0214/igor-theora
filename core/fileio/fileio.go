// Package fileio owns file replacement and reads that can overlap replacement.
package fileio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Rename retries Windows handle conflicts for at most 1.91 seconds of waiting.
func Rename(oldpath, newpath string) error {
	return retry(func() error { return os.Rename(oldpath, newpath) }, time.Sleep, transientError)
}

// ReadFile reads a replacement target, retrying Windows handle conflicts.
func ReadFile(path string) ([]byte, error) {
	var data []byte
	err := retry(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	}, time.Sleep, transientError)
	return data, err
}

// WriteFile replaces path only after the new contents have been synced and closed.
// Its parent directory must already exist.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	return writeFile(path, data, mode, Rename)
}

// WriteNewFile publishes complete contents only if path does not already exist.
func WriteNewFile(path string, data []byte, mode os.FileMode) error {
	return writeFile(path, data, mode, os.Link)
}

func writeFile(path string, data []byte, mode os.FileMode, publish func(string, string) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".fileio-*")
	if err != nil {
		return err
	}
	defer func() {
		removeErr := retry(func() error { return os.Remove(f.Name()) }, time.Sleep, transientError)
		// Once published, a held handle on the final name must not turn success into failure.
		if err != nil && removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	defer f.Close()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publish(f.Name(), path)
}

func retry(operation func() error, wait func(time.Duration), retryable func(error) bool) error {
	delay := 10 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := operation()
		if err == nil || attempt == 8 || !retryable(err) {
			return err
		}
		wait(min(delay, 640*time.Millisecond))
		delay *= 2
	}
}

// RemoveAll also removes trees that tools leave read-only, such as Go's module
// cache: on Linux a file cannot be unlinked from a directory without write permission.
func RemoveAll(path string) error {
	err := os.RemoveAll(path)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}
