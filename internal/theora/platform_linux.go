package theora

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const workerName = "theora-worker"

func systemVersion() string {
	var name unix.Utsname
	if err := unix.Uname(&name); err != nil {
		return "Linux"
	}
	return unix.ByteSliceToString(name.Sysname[:]) + " " + unix.ByteSliceToString(name.Release[:])
}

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

// stayAwake keeps systemd from putting the PC to sleep for being idle until release. The lock goes with the command that
// holds it, which ends when its input closes, also when the console dies.
func stayAwake(ctx context.Context, why string) (release func(), err error) {
	cmd := exec.CommandContext(ctx, "systemd-inhibit", "--what=idle", "--mode=block", "--who=Theora", "--why="+why, "sh", "-c", "echo; exec cat")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	release = func() {
		in.Close()
		cmd.Wait()
	}
	// The command runs only once the lock is held.
	if _, err := out.Read(make([]byte, 1)); err != nil {
		release()
		return nil, fmt.Errorf("systemd-inhibit: %s", bytes.TrimSpace(stderr.Bytes()))
	}
	return release, nil
}

// pluggedIn is false while a battery of the PC itself, not of a mouse, runs down.
func pluggedIn() bool {
	batteries, _ := filepath.Glob("/sys/class/power_supply/*/status")
	for _, battery := range batteries {
		status, _ := os.ReadFile(battery)
		scope, _ := os.ReadFile(filepath.Join(filepath.Dir(battery), "scope"))
		if string(bytes.TrimSpace(status)) == "Discharging" && string(bytes.TrimSpace(scope)) != "Device" {
			return false
		}
	}
	return true
}
