package sandbox

import (
	"bytes"
	"cmp"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type terminalSys struct {
	pty *os.File
	pid int
}

// StartTerminal runs $SHELL on a pseudo terminal under worker's KeepTerminal, the leader
// of a new session.
func StartTerminal(worker, dir string, cols, rows int) (*Terminal, error) {
	shell := cmp.Or(os.Getenv("SHELL"), "/bin/sh")
	cmd := exec.Command(worker, "terminal", shell)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return nil, err
	}
	// pty leaves its file blocking, and closing a blocking file does not end a read in
	// progress. A process that left the session can hold the terminal open, so read a
	// non-blocking copy that Close always interrupts. The copy is close-on-exec like the
	// original: a child that held it would keep the terminal from hanging up when this process dies.
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err == nil {
		err = unix.SetNonblock(fd, true)
	}
	f.Close()
	if err != nil {
		unix.Close(fd)
		killSession(cmd.Process.Pid)
		cmd.Wait()
		return nil, err
	}
	f = os.NewFile(uintptr(fd), "/dev/ptmx")
	t := &Terminal{Name: filepath.Base(shell), done: make(chan struct{}), terminalSys: terminalSys{pty: f, pid: cmd.Process.Pid}}
	go func() {
		cmd.Wait()
		t.exit = cmd.ProcessState.ExitCode()
		// While a member lives the kernel does not reuse the session's number.
		killSession(t.pid)
		close(t.done)
	}()
	return t, nil
}

// KeepTerminal runs shell on this process's terminal and, when the shell ends or the
// terminal hangs up because the console died, kills the rest of the session. Shells such
// as dash do not pass a hangup on to their jobs. It returns the shell's exit code.
func KeepTerminal(shell string) (int, error) {
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, unix.SIGHUP)
	cmd := exec.Command(shell)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	ended := make(chan struct{})
	go func() {
		cmd.Wait()
		close(ended)
	}()
	select {
	case <-hangup:
	case <-ended:
	}
	err := killSession(os.Getpid())
	<-ended
	return cmd.ProcessState.ExitCode(), err
}

func winsize(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(1, min(cols, 1000))), Rows: uint16(max(1, min(rows, 1000)))}
}

// Resize does not use pty.Setsize, whose Fd call would make the file blocking again.
func (t *Terminal) Resize(cols, rows int) error {
	raw, err := t.pty.SyscallConn()
	if err != nil {
		return err
	}
	size := winsize(cols, rows)
	ctl := raw.Control(func(fd uintptr) {
		err = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: size.Rows, Col: size.Cols})
	})
	return errors.Join(ctl, err)
}

func (t *Terminal) Read(p []byte) (int, error)  { return t.pty.Read(p) }
func (t *Terminal) Write(p []byte) (int, error) { return t.pty.Write(p) }

func (t *Terminal) release() error {
	err := killSession(t.pid)
	<-t.done
	return errors.Join(err, t.pty.Close())
}

// killSession kills every live process of session sid, the shell's jobs in their own
// process groups too, until a pass finds none it has not killed: a killed process can no
// longer fork, so its children all show by then. A process that started its own session left it.
// The caller, the session's leader in KeepTerminal, is spared.
func killSession(sid int) error {
	killed := map[int]bool{}
	for {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return err
		}
		found := false
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			stat, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
			if err != nil {
				continue // it ended
			}
			// After "pid (name)" come state, parent, group and session.
			fields := bytes.Fields(stat[bytes.LastIndexByte(stat, ')')+1:])
			if killed[pid] || pid == os.Getpid() || len(fields) < 4 || string(fields[0]) == "Z" || string(fields[3]) != strconv.Itoa(sid) {
				continue
			}
			if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
				return err
			}
			killed[pid], found = true, true
		}
		if !found {
			return nil
		}
	}
}
