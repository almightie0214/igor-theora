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

func startPlatformJob(cmd *exec.Cmd, _ bool) (*runningJob, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &runningJob{processGroup: processGroup(cmd.Process.Pid), wait: func() (int, error) {
		err := cmd.Wait()
		return cmd.ProcessState.ExitCode(), err
	}, pid: cmd.Process.Pid}, nil
}

// interrupt does what Ctrl+C in a terminal does, and waits for the programs to end.
func (g processGroup) interrupt(limit time.Duration) error {
	err := unix.Kill(-int(g), unix.SIGINT)
	for until, live := time.Now().Add(limit), true; err == nil && live && time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		live, err = g.live()
	}
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

func (g processGroup) close() error { return g.kill(0) }
func (g processGroup) kill(_ time.Duration) error {
	err := unix.Kill(-int(g), unix.SIGKILL)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

// A /proc entry can disappear before open (ENOENT) or during read (ESRCH).
func processGone(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH)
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
		if err != nil && !processGone(err) {
			return total, err
		}
	}
	return total, nil
}

func (p *progress) addProcess(dir string) error {
	// io needs ptrace read access, which a process loses for a moment while it
	// execs or drops privileges. rchar and wchar count bytes, not failed calls.
	// What the kernel reads of a program's own file as it runs is in read_bytes only.
	data, err := os.ReadFile(filepath.Join(dir, "io"))
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, val, _ := strings.Cut(line, ": ")
		if key == "rchar" || key == "wchar" || key == "read_bytes" {
			n, err := strconv.ParseUint(val, 10, 64)
			if err != nil {
				return err
			}
			p.io += n
		}
	}
	return nil
}
