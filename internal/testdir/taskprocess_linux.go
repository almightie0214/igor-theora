package testdir

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// Workers start their own process groups. A private session keeps those
// groups identifiable even when the Task exits before its pipe writers.
type taskTree struct{ sid int }

func prepareTaskTree(cmd *exec.Cmd) (*taskTree, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL}
	return &taskTree{}, nil
}

func (tree *taskTree) attach(p *os.Process) error { tree.sid = p.Pid; return nil }
func (*taskTree) close() error                    { return nil }

func (tree *taskTree) members() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		if sid, err := unix.Getsid(pid); err == nil && sid == tree.sid {
			roots = append(roots, entry.Name())
		}
	}
	return roots, nil
}

func (tree *taskTree) activity() (uint64, error) {
	roots, err := tree.members()
	if err != nil {
		return 0, err
	}
	return ProcessTreeIO(roots...)
}

func (tree *taskTree) kill() error {
	return waitTaskTree(tree.killRemaining, tree.activity)
}

// Pin each member and recheck its session before signaling. Polling the
// pidfd distinguishes a dead process awaiting reaping from a live writer.
func (tree *taskTree) killRemaining() (bool, error) {
	members, err := tree.members()
	if err != nil {
		return false, err
	}
	empty := true
	for _, name := range members {
		pid, _ := strconv.Atoi(name)
		fd, err := unix.PidfdOpen(pid, 0)
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		if err != nil {
			return false, err
		}
		sid, err := unix.Getsid(pid)
		if err == nil && sid == tree.sid {
			var n int
			n, err = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0)
			if err == nil && n == 0 {
				empty = false
				err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
			}
		}
		if errors.Is(err, unix.ESRCH) {
			err = nil
		}
		if err = errors.Join(err, unix.Close(fd)); err != nil {
			return false, err
		}
	}
	return empty, nil
}
