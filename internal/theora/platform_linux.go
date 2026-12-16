package theora

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

const workerName = "theora-worker"

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func hideInput(stdin *os.File) (func(), error) {
	fd := int(stdin.Fd())
	attr, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if errors.Is(err, unix.ENOTTY) {
		return func() {}, nil
	}
	if err != nil {
		return nil, err
	}
	silent := *attr
	silent.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &silent); err != nil {
		return nil, err
	}
	return func() { unix.IoctlSetTermios(fd, unix.TCSETS, attr) }, nil
}

func lockBarrier(f *os.File) error {
	// OFD locks also serialize independent opens in the same process.
	// The long-lived console owns a separate flock on this inode.
	region := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0, Start: 512, Len: 1}
	for {
		err := unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLKW, &region)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func portUnavailable(err error) bool {
	return errors.Is(err, unix.EADDRINUSE)
}
