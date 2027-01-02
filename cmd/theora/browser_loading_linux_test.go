package main_test

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func linkBrowser(dir string) ([]string, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	// Go reads the limits of its container every few seconds, and a browser that is stuck reads nothing.
	return []string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), "GODEBUG=containermaxprocs=0,updatemaxprocs=0"},
		os.Symlink(binaryPath("model-theora"), filepath.Join(dir, "microsoft-edge"))
}

// pause does not go through the timers of Go, which write and read a few bytes each time.
func pause(seconds int64) { unix.Nanosleep(&unix.Timespec{Sec: seconds}, nil) }

// loadPart reads a part as the kernel does of a program that runs: from the disk, and through its memory.
func loadPart(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		return err
	}
	data, err := unix.Mmap(int(f.Fd()), 0, os.Getpagesize(), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		return err
	}
	if data[0] != 'p' {
		return os.ErrInvalid
	}
	return unix.Munmap(data)
}

func becomeBrowser(path string) error {
	return syscall.Exec(path, append([]string{path}, os.Args[1:]...), os.Environ())
}
