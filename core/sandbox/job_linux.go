package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type processGroup int

func startJob(cmd *exec.Cmd) (*runningJob, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &runningJob{processGroup(cmd.Process.Pid), func() (int, error) {
		err := cmd.Wait()
		return cmd.ProcessState.ExitCode(), err
	}}, nil
}

func (g processGroup) close() error { return g.kill() }
func (g processGroup) kill() error {
	err := unix.Kill(-int(g), unix.SIGKILL)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

// Each command has its own group. EOF gives the worker time to kill and reap
// those groups before the launcher itself is stopped.
func (g processGroup) stopWorker(input *os.File, exited <-chan struct{}, grace time.Duration) {
	input.Close()
	select {
	case <-exited:
	case <-time.After(grace):
		g.kill()
	}
}

func (g processGroup) sample(output uint64) (progress, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return progress{}, err
	}
	total := progress{output: output}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		pgid, err := unix.Getpgid(pid)
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		if err != nil {
			return total, err
		}
		if pgid != int(g) {
			continue
		}
		err = total.addProcess(filepath.Join("/proc", entry.Name()))
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, unix.ESRCH) {
			return total, err
		}
	}
	return total, nil
}

func (p *progress) addProcess(dir string) error {
	// io needs ptrace read access, which a process loses for a moment while it
	// execs or drops privileges. rchar and wchar count bytes, not failed calls.
	data, err := os.ReadFile(filepath.Join(dir, "io"))
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, val, _ := strings.Cut(line, ": ")
		if key == "rchar" || key == "wchar" {
			n, err := strconv.ParseUint(val, 10, 64)
			if err != nil {
				return err
			}
			p.io += n
		}
	}
	return nil
}
