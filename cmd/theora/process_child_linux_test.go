package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/unix"
)

func hasDesktopShell() bool { return true }

func childPID(t *testing.T, parent int, exe string, skip int) int {
	t.Helper()
	lists, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", parent))
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range lists {
		children, err := os.ReadFile(list)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for child := range strings.FieldsSeq(string(children)) {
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
func trackConsole(_ *testing.T, console *os.Process) (processIO, func()) {
	return processActivity(console), func() {}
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
