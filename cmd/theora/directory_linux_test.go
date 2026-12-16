package main_test

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func watchDirectory(dir string) (func(time.Duration) error, func() error, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fd), dir)
	_, err = unix.InotifyAddWatch(fd, dir, unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVED_FROM|unix.IN_MOVED_TO)
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	// Deleting a large run can make progress long before the directory goes away.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	for _, entry := range entries {
		if entry.IsDir() {
			_, err = unix.InotifyAddWatch(fd, filepath.Join(dir, entry.Name()), unix.IN_DELETE|unix.IN_MOVED_FROM)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, errors.Join(err, f.Close())
			}
		}
	}
	next := func(idle time.Duration) error {
		if err := f.SetReadDeadline(time.Now().Add(idle)); err != nil {
			return err
		}
		var buf [16384]byte
		_, err := f.Read(buf[:])
		return err
	}
	return next, f.Close, nil
}
