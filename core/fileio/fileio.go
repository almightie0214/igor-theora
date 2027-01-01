// Package fileio owns file replacement and reads that can overlap replacement.
package fileio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Rename retries Windows handle conflicts for at most 1.91 seconds of waiting.
func Rename(oldpath, newpath string) error {
	return retry(func() error { return os.Rename(oldpath, newpath) })
}

// ReadFile reads a replacement target, retrying Windows handle conflicts.
func ReadFile(path string) ([]byte, error) {
	var data []byte
	err := retry(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// WriteFile replaces path only after the new contents have been synced and closed.
// Its parent directory must already exist.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	return writeFile(path, data, mode, Rename)
}

// WriteNewFile reports whether it published the file. Losing a creation race
// is normal, but a failure to remove the unpublished temporary file is an error.
func WriteNewFile(path string, data []byte, mode os.FileMode) (created bool, err error) {
	err = writeFile(path, data, mode, func(temp, dest string) error {
		linkErr := os.Link(temp, dest)
		if errors.Is(linkErr, os.ErrExist) {
			return nil
		}
		created = linkErr == nil
		return linkErr
	})
	return created, err
}

func writeFile(path string, data []byte, mode os.FileMode, publish func(string, string) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".fileio-"+strconv.Itoa(os.Getpid())+"-*")
	if err != nil {
		return err
	}
	defer func() {
		removeErr := retry(func() error { return os.Remove(f.Name()) })
		if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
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

// SweepHomeWrites only visits harness-owned settings and archive directories.
func SweepHomeWrites(home string) error {
	configErr := SweepWrites(filepath.Join(home, "config"))
	archive := filepath.Join(home, "archive")
	info, err := os.Lstat(archive)
	if errors.Is(err, os.ErrNotExist) {
		return configErr
	}
	if err != nil {
		return errors.Join(configErr, err)
	}
	if !info.IsDir() {
		return errors.Join(configErr, &os.PathError{Op: "read directory", Path: archive, Err: fs.ErrInvalid})
	}
	projects, err := os.ReadDir(archive)
	for _, project := range projects {
		if project.IsDir() {
			err = errors.Join(err, SweepWrites(filepath.Join(archive, project.Name())))
		}
	}
	return errors.Join(configErr, err)
}

// sweepWrites reclaims unpublished atomic writes of processes that have exited.
func SweepWrites(dir string) error {
	info, statErr := os.Lstat(dir)
	if errors.Is(statErr, os.ErrNotExist) {
		return nil
	}
	if statErr != nil {
		return statErr
	}
	if !info.IsDir() {
		return &os.PathError{Op: "read directory", Path: dir, Err: fs.ErrInvalid}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := fs.ReadDir(root.FS(), ".")
	for _, entry := range files {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		suffix, ok := strings.CutPrefix(name, ".fileio-")
		owner, _, found := strings.Cut(suffix, "-")
		pid, parseErr := strconv.ParseInt(owner, 10, 32)
		if !ok || !found || parseErr != nil || pid < 1 {
			continue
		}
		gone, check := writerGone(int(pid))
		if check != nil {
			err = errors.Join(err, &os.PathError{Op: "check writer", Path: filepath.Join(dir, name), Err: check})
		} else if gone {
			if rm := root.Remove(name); rm != nil && !errors.Is(rm, os.ErrNotExist) {
				err = errors.Join(err, rm)
			}
		}
	}
	return err
}

func retry(operation func() error) error {
	delay := 10 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := operation()
		if err == nil || attempt == 8 || !transientError(err) {
			return err
		}
		time.Sleep(min(delay, 640*time.Millisecond))
		delay *= 2
	}
}

// RemoveAll also removes trees that tools leave read-only, such as Go's module
// cache: on Linux a file cannot be unlinked from a directory without write permission.
// On Windows a virus scanner or a program that is ending may hold a file for a moment more.
func RemoveAll(path string) error {
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrPermission) {
		_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	}
	return retry(func() error { return os.RemoveAll(path) })
}
