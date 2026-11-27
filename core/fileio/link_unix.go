//go:build !windows

package fileio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// LinkDir creates a Unix directory symlink at link pointing to target.
func LinkDir(target, link string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("link target is not a directory: %s", target)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		return err
	}
	return os.Symlink(absTarget, link)
}

// IsDirLink reports whether path is a directory symlink.
func IsDirLink(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}

// UnlinkDir removes link only when it is a directory link, leaving the target directory intact.
func UnlinkDir(link string) error {
	ok, err := IsDirLink(link)
	if err != nil {
		return err
	}
	if !ok {
		if _, statErr := os.Lstat(link); errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("not a directory link: %s", link)
	}
	if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
