//go:build !windows

package studio

import (
	"errors"
	"os"
)

func openOwnedGitIndexLock(path string, create bool) (*os.File, error) {
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE | os.O_EXCL
	}
	return os.OpenFile(path, flags, 0600)
}

func inspectGitIndexLock(path string) (*os.File, error) { return os.Open(path) }

func gitIndexLockIdentity(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.Join(ErrConflict, err)
	}
	return integrationDirectoryIdentity(f.Name())
}

func removeOwnedGitIndexLock(*os.File) error {
	return errors.New("exact-handle Git lock deletion is unavailable on this platform")
}
