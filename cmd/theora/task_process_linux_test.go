package main_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// A detached run writes stdout to its own home's run log. A pidfd pins the process across exit and PID reuse.
func taskWaitForRunExit(t *testing.T, _ *testConsole, home string) {
	t.Helper()
	procs, err := os.ReadDir("/proc")
	if err != nil {
		t.Error(err)
		return
	}
	for _, entry := range procs {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join("/proc", entry.Name())
		exe, _ := os.Readlink(filepath.Join(dir, "exe"))
		if exe != binaryPath("model-theora") {
			continue
		}
		fd, err := unix.PidfdOpen(pid, 0)
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		if err != nil {
			t.Error(err)
			return
		}
		log, err := os.Readlink(filepath.Join(dir, "fd", "1"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
		if err == nil && filepath.Dir(log) == filepath.Join(home, "data", "run-logs") {
			taskWaitPID(t, fd, pid)
		}
		if err := unix.Close(fd); err != nil {
			t.Error(err)
		}
	}
}

func taskWaitPID(t *testing.T, fd, pid int) {
	t.Helper()
	timeout := 15000
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, timeout)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Error(err)
			return
		}
		if n > 0 {
			return
		}
		t.Errorf("detached theora run did not exit: %d", pid)
		if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
			t.Error(err)
			return
		}
		timeout = -1
	}
}
