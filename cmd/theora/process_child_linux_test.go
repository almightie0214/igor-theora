package main_test

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"testing"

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

func waitHandle(handle uintptr) error {
	for {
		_, err := unix.Poll([]unix.PollFd{{Fd: int32(handle), Events: unix.POLLIN}}, -1)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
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

// waitProcessEnd fails the test if process pid has not ended within 30 seconds.
func waitProcessEnd(t *testing.T, pid int) {
	t.Helper()
	fd, err := unix.PidfdOpen(pid, 0)
	if errors.Is(err, unix.ESRCH) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 30000)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n == 0 {
			t.Fatalf("process %d still runs: %v", pid, err)
		}
		return
	}
}
