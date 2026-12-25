package browser

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

const connectionRefused = syscall.ECONNREFUSED

// Find gives the program of the browser that this computer has, empty for none.
func Find() string {
	for _, name := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// lead has a program about to start take what it is told from read and answer on write. It holds its profile, the folder that it
// starts in, until it ends, for held.
func lead(cmd *exec.Cmd, read, write *os.File) (func(), error) {
	profile, err := os.Open(cmd.Dir)
	if err != nil {
		return nil, err
	}
	if err := lock(profile, unix.LOCK_SH); err != nil {
		return nil, errors.Join(err, profile.Close())
	}
	cmd.ExtraFiles = []*os.File{read, write, profile} // It knows the first two as 3 and 4.
	return func() { profile.Close() }, nil
}

// held fails while a browser has a profile. A folder can be removed here all the same, but the browser would make it anew.
func held(profile string) error {
	folder, err := os.Open(profile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(lock(folder, unix.LOCK_EX), folder.Close())
}

func lock(folder *os.File, how int) error {
	if err := unix.Flock(int(folder.Fd()), how|unix.LOCK_NB); err != nil {
		return &os.PathError{Op: "lock", Path: folder.Name(), Err: err}
	}
	return nil
}
