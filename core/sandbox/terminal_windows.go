package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/lang"
)

type terminalSys struct {
	// mu keeps Resize off the console once the shell's end closed it: it is 0 then.
	mu           sync.Mutex
	console, job windows.Handle
	shell        uint32
	in, out      *os.File
}

// KeepTerminal is only for Linux: here the job ends what the shell leaves.
func KeepTerminal(string) (int, error) {
	return 0, lang.Errorf("Windows 터미널은 job이 셸의 프로세스를 정리한다")
}

// StartTerminal runs a shell on a pseudo console in a job that kills what is left when
// the shell or this process ends.
func StartTerminal(_ string, shell Shell, dir string, cols, rows int) (*Terminal, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	t := &Terminal{Name: shell.tab(), Opaque: shell.opaque, done: make(chan struct{}), terminalSys: terminalSys{in: os.NewFile(uintptr(inW), "terminal-in"), out: os.NewFile(uintptr(outR), "terminal-out")}}
	err := windows.CreatePseudoConsole(size(cols, rows), inR, outW, 0, &t.console)
	// The console holds its own copies of its ends.
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	if err != nil {
		return nil, errors.Join(err, t.in.Close(), t.out.Close())
	}
	if t.job, err = killingJob(); err != nil {
		windows.ClosePseudoConsole(t.console)
		return nil, errors.Join(err, t.in.Close(), t.out.Close())
	}
	cmd := exec.Command(shell.path, shell.args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), shell.env...)
	info, err := createJobProcess(cmd, t.job, nil, t.console, 0)
	if err != nil {
		windows.CloseHandle(t.job)
		windows.ClosePseudoConsole(t.console)
		return nil, errors.Join(err, t.in.Close(), t.out.Close())
	}
	windows.CloseHandle(info.Thread)
	t.shell = info.ProcessId
	go func() {
		windows.WaitForSingleObject(info.Process, windows.INFINITE)
		var code uint32
		windows.GetExitCodeProcess(info.Process, &code)
		windows.CloseHandle(info.Process)
		t.exit = int(code)
		t.mu.Lock()
		windows.TerminateJobObject(t.job, 1)
		// Closing the console ends its host, so reading the output reaches its end.
		windows.ClosePseudoConsole(t.console)
		t.console = 0
		t.mu.Unlock()
		close(t.done)
	}()
	return t, nil
}

func size(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(max(1, min(cols, 1000))), Y: int16(max(1, min(rows, 1000)))}
}

func (t *Terminal) Read(p []byte) (int, error)  { return t.out.Read(p) }
func (t *Terminal) Write(p []byte) (int, error) { return t.in.Write(p) }
func (t *Terminal) Resize(cols, rows int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.console == 0 {
		return nil // the shell ended
	}
	return windows.ResizePseudoConsole(t.console, size(cols, rows))
}

// Running names what the shell started that still runs, the first of it, and is empty when nothing
// does. Only those join the job beside the shell. Of an opaque shell it knows nothing.
func (t *Terminal) Running() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.console == 0 {
		return "", nil // the shell ended
	}
	var in struct {
		assigned, listed uint32
		ids              [256]uintptr
	}
	err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&in)), uint32(unsafe.Sizeof(in)), nil)
	if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
		return "", err
	}
	if t.Opaque {
		return "", nil
	}
	copies := ""
	for _, id := range in.ids[:in.listed] {
		name := processName(uint32(id))
		switch {
		// The host of a program with a console of its own ends with that program.
		case uint32(id) == t.shell || name == "" || name == "conhost":
		case name == t.Name:
			copies = name // Git Bash starts a program from a copy of itself, which stays beside it.
		default:
			return name, nil
		}
	}
	return copies, nil
}

// processName is the name of a process's program, empty when the process has ended.
func processName(id uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, id)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(process, 0, &path[0], &size) != nil {
		return ""
	}
	name := filepath.Base(windows.UTF16ToString(path[:size]))
	return strings.TrimSuffix(name, filepath.Ext(name))
}

func (t *Terminal) release() error {
	err := windows.TerminateJobObject(t.job, 1)
	<-t.done
	return errors.Join(err, windows.CloseHandle(t.job), t.in.Close(), t.out.Close())
}
