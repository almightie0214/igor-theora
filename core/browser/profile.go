package browser

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const locked = ".lock"

// newProfile makes a folder for what the browser keeps while it runs. It holds the cookies of where somebody logged in, so
// nothing of it stays: remove takes it away. Who made it holds a lock beside it, by which Sweep knows what is left over.
func newProfile(profiles string) (folder string, remove func() error, err error) {
	if err := fileio.EnsurePrivateDirectory(profiles); err != nil {
		return "", nil, err
	}
	folder = filepath.Join(profiles, rand.Text())
	release, _, err := fileio.TryLockFile(folder + locked)
	if err != nil {
		return "", nil, err
	}
	remove = func() error {
		return errors.Join(fileio.RemoveAll(folder), release(), os.Remove(folder+locked))
	}
	if err := os.Mkdir(folder, 0700); err != nil {
		return "", nil, errors.Join(err, remove())
	}
	return folder, remove, nil
}

// Sweep removes the profiles that consoles which died left behind.
func Sweep(profiles string) error {
	entries, err := os.ReadDir(profiles)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, e := range entries {
		folder := filepath.Join(profiles, strings.TrimSuffix(e.Name(), locked))
		release, free, failed := fileio.TryLockFile(folder + locked)
		if free { // Nobody uses it.
			failed = errors.Join(fileio.RemoveAll(folder), release(), os.Remove(folder+locked))
		}
		err = errors.Join(err, failed)
	}
	return err
}
