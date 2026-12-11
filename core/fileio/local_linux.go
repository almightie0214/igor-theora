package fileio

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Resolve from the source directory in one kernel operation, even if another
// process replaces a listed entry or one of its ancestors with a symlink.
func OpenLocal(source *os.File, name string, directory bool) (*os.File, error) {
	flags := uint64(unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK)
	if directory {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat2(int(source.Fd()), name, &unix.OpenHow{Flags: flags, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, &os.PathError{Op: "open local entry", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), filepath.Join(source.Name(), name)), nil
}

// nonBlocking keeps opening a FIFO from waiting for a writer.
const nonBlocking = unix.O_NONBLOCK
