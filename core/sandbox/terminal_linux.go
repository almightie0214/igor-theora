package sandbox

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/almightie0214/igor-theora/core/lang"
)

type terminalSys struct {
	pty    *os.File
	keeper int   // KeepTerminal's process
	failed error // what KeepTerminal could not clean up, published by closing done
}

// StartTerminal runs a shell on a pseudo terminal under worker's KeepTerminal, the leader
// of a new session. Closing the terminal hangs it up, and KeepTerminal ends everything.
func StartTerminal(worker string, shell Shell, dir string, cols, rows int) (*Terminal, error) {
	cmd := exec.Command(worker, "terminal", shell.path)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "TERM=xterm-256color", "THEORA_WORKER_LANGUAGE="+string(lang.Current())), shell.env...)
	// KeepTerminal's own errors; the shell writes to the terminal.
	var failed strings.Builder
	cmd.Stderr = &failed
	f, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return nil, err
	}
	// pty leaves its file blocking, and closing a blocking file does not end a read in
	// progress. Read a non-blocking copy that Close always interrupts. The copy is
	// close-on-exec like the original: a child that held it would keep the terminal from
	// hanging up when this process dies.
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err == nil {
		err = unix.SetNonblock(fd, true)
	}
	f.Close()
	if err != nil {
		unix.Close(fd) // the last copy: KeepTerminal ends on the hangup
		cmd.Wait()
		return nil, err
	}
	t := &Terminal{Name: shell.tab(), done: make(chan struct{}),
		terminalSys: terminalSys{pty: os.NewFile(uintptr(fd), "/dev/ptmx"), keeper: cmd.Process.Pid}}
	go func() {
		cmd.Wait()
		t.exit = cmd.ProcessState.ExitCode()
		// When KeepTerminal ended everything, reading reaches the terminal's end after the
		// last output. A process it could not end may hold the terminal open: then reading
		// ends with the output already written.
		if failed.Len() > 0 {
			t.failed = errors.New(strings.TrimSpace(failed.String()))
			t.pty.SetReadDeadline(time.Now())
		}
		close(t.done)
	}()
	return t, nil
}

// KeepTerminal runs shell on this process's terminal as a child subreaper: every process
// the shell starts, a daemon that left the session too, stays its descendant. When the
// shell ends or the terminal hangs up (it was closed, or the console died) it kills them
// all. Shells such as dash do not pass a hangup on to their jobs. It returns the shell's
// exit code, 128 plus the signal for a killed shell. A process that stays in an
// uninterruptible wait does not die; when none ends for terminalStall, KeepTerminal names
// those left and returns.
func KeepTerminal(shell string) (int, error) {
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, unix.SIGHUP)
	// Keys a person presses reach the foreground group, this one until the shell takes the
	// terminal. Caught signals go back to default in the shell.
	signal.Notify(make(chan os.Signal, 1), unix.SIGINT, unix.SIGQUIT, unix.SIGTSTP)
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return 0, err
	}
	// The terminal is open for reading and writing on every standard handle.
	p, err := os.StartProcess(shell, []string{shell}, &os.ProcAttr{Files: []*os.File{os.Stdin, os.Stdout, os.Stdin}})
	if err != nil {
		return 0, err
	}
	type exit struct {
		pid    int
		status unix.WaitStatus
	}
	// Orphans the subreaper adopts are reaped here as they end.
	reaped := make(chan exit)
	go func() {
		defer close(reaped)
		for {
			var e exit
			pid, err := unix.Wait4(-1, &e.status, 0, nil)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil {
				return // ECHILD: no descendant is left
			}
			e.pid = pid
			reaped <- e
		}
	}()
	code, ending := 0, false
	var failed error
	stall := time.NewTimer(time.Hour)
	stall.Stop()
	for {
		select {
		case <-stall.C:
			left, _ := killChildren()
			return code, errors.Join(failed, lang.Errorf("%s 동안 끝나지 않은 터미널 프로세스: %s", terminalStall, strings.Join(left, ", ")))
		case <-hangup:
			ending = true
		case e, ok := <-reaped:
			if !ok {
				return code, failed
			}
			if e.pid == p.Pid {
				code, ending = e.status.ExitStatus(), true
				if e.status.Signaled() {
					code = 128 + int(e.status.Signal())
				}
			}
		}
		// A killed process's children become this one's before it can be reaped, so
		// killing again after every reap reaches them all.
		if !ending {
			continue
		}
		stall.Reset(terminalStall) // a reap is progress
		if _, err := killChildren(); err != nil && failed == nil {
			failed = err
		}
	}
}

// terminalStall is how long KeepTerminal waits for one of the processes it killed to end.
const terminalStall = 10 * time.Second

// killChildren kills this process's living children and names them.
func killChildren() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var killed []string
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		state, parent, name, err := processStat(pid)
		if err != nil || state == "Z" || parent != os.Getpid() {
			continue // it ended
		}
		if err := unix.Kill(pid, unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
			return killed, lang.Errorf("터미널 프로세스 %d 끝내기 실패: %w", pid, err)
		}
		killed = append(killed, lang.Say("%d %s(상태 %s)", pid, name, state))
	}
	return killed, nil
}

// processStat reads a process's state, parent and name from /proc.
func processStat(pid int) (state string, parent int, name string, err error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", 0, "", err
	}
	open, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	// After "pid (name)" come state and parent.
	fields := bytes.Fields(stat[end+1:])
	if open < 0 || len(fields) < 2 {
		return "", 0, "", lang.Errorf("/proc/%d/stat 형식 오류", pid)
	}
	parent, err = strconv.Atoi(string(fields[1]))
	return string(fields[0]), parent, string(stat[open+1 : end]), err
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

// Running names what the shell started that still runs, the first of it, and is empty when nothing
// does: a child of the shell, or an orphan KeepTerminal adopted beside it.
func (t *Terminal) Running() (string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return "", err
	}
	parents, names, kept := map[int]int{}, map[int]string{}, []int{}
	for _, entry := range entries {
		if pid, err := strconv.Atoi(entry.Name()); err == nil {
			if state, parent, name, err := processStat(pid); err == nil && state != "Z" {
				parents[pid], names[pid] = parent, name
				if parent == t.keeper {
					kept = append(kept, pid)
				}
			}
		}
	}
	slices.Sort(kept)
	// The shell is the first the keeper started.
	for _, pid := range slices.Sorted(maps.Keys(parents)) {
		if len(kept) > 0 && (parents[pid] == kept[0] || parents[pid] == t.keeper && pid != kept[0]) {
			return names[pid], nil
		}
	}
	return "", nil
}

// release closes the terminal; the hangup has KeepTerminal end everything and exit.
func (t *Terminal) release() error {
	err := t.pty.Close()
	<-t.done
	return errors.Join(err, t.failed)
}
