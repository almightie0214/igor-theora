package main_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/unix"
)

func hasDesktopShell() bool { return true }

func childPID(t *testing.T, parent int, exe string, skip int) int {
	t.Helper()
	children, err := testdir.ChildPIDs(strconv.Itoa(parent))
	if err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		path, err := os.Readlink("/proc/" + child + "/exe")
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if path == exe && child != strconv.Itoa(skip) {
			pid, err := strconv.Atoi(child)
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
	}
	return 0
}

// endWithTest kills the child when the test process ends, also when it is killed or a
// test panics. The signal follows the creating thread; test goroutines never lock theirs.
// The console's workers end on their closed input, and detached runs on their unreachable model.
func endWithTest(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }

func privateConsole(cmd *exec.Cmd) { cmd.SysProcAttr.Setsid = true }

func closeConsoleWindow(_ *testing.T, pid int) error { return unix.Kill(pid, unix.SIGHUP) }

func prepareCLIProcess() {}

func interruptRun(_ *testing.T, pid int) error { return unix.Kill(pid, unix.SIGINT) }

func processActivity(proc *os.Process) processIO {
	return func() (uint64, error) { return testdir.ProcessTreeIO(strconv.Itoa(proc.Pid)) }
}

// A detached run is reparented when the console dies.
func runActivity(_ *testConsole, child *os.Process) processIO { return processActivity(child) }

// FindProcess can return a handle-less Process both for ESRCH and for
// unavailable pidfds. Only ESRCH proves that this PID is already gone.
func waitPID(parent context.Context, pid int) (err error) {
	fd, err := unix.PidfdOpen(pid, 0)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	ctx, cancel := testdir.IdleContext[struct{}](parent, nil, 30*time.Second, func() (uint64, error) {
		return testdir.ProcessTreeIO(strconv.Itoa(pid))
	})
	defer cancel()
	return waitHandle(ctx, uintptr(fd))
}

func pollHandle(handle uintptr, ms int) (bool, error) {
	fds := []unix.PollFd{{Fd: int32(handle), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, ms)
	if errors.Is(err, unix.EINTR) {
		return false, nil
	}
	if n > 0 && fds[0].Revents&unix.POLLIN == 0 {
		return false, unix.EBADF
	}
	return n > 0, err
}

// Linux can unlink an open file and has no persistent grants.
func processForgetLockedGrants(home, repo string) error { return nil }

// Linux can remove a directory that a terminating process still holds. Processes that
// outlive the console are waited for when the test home is removed (testdir.Home).
func trackProcessTree(_ *testing.T, console *os.Process) (processTree, func()) {
	return processTree{processActivity(console)}, func() {}
}

type processTree struct{ activity processIO }

// The watcher is idle until the console exits. Its own recovery is
// monitored separately by waitWatcher.
func (processTree) consoleActivity(_ *testing.T, console, guard *os.Process) processIO {
	return func() (uint64, error) {
		children, err := testdir.ChildPIDs(strconv.Itoa(console.Pid))
		if err != nil {
			return 0, err
		}
		if guard != nil {
			children = slices.DeleteFunc(children, func(pid string) bool { return pid == strconv.Itoa(guard.Pid) })
		}
		return testdir.ProcessTreeIO(children...)
	}
}
