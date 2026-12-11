package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type terminalSys struct {
	// mu keeps Resize and State off handles the shell's end or Close has closed: they are 0 then.
	mu           sync.Mutex
	console, job windows.Handle
	in, out      *os.File
}

// KeepTerminal is only for Linux: here the job ends what the shell leaves.
func KeepTerminal(string) (int, error) {
	return 0, errors.New("Windows 터미널은 job이 셸의 프로세스를 정리한다")
}

// StartTerminal runs PowerShell 7 if it is installed, else Windows PowerShell, on a
// pseudo console in a job that kills what is left when the shell or this process ends.
func StartTerminal(_, dir string, cols, rows int) (*Terminal, error) {
	shell := "powershell.exe"
	if path, err := exec.LookPath("pwsh.exe"); err == nil {
		shell = path
	}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	t := &Terminal{Name: "PowerShell", done: make(chan struct{}), terminalSys: terminalSys{in: os.NewFile(uintptr(inW), "terminal-in"), out: os.NewFile(uintptr(outR), "terminal-out")}}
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
	cmd := exec.Command(shell, "-NoLogo")
	cmd.Dir = dir
	info, err := createJobProcess(cmd, t.job, nil, t.console)
	if err != nil {
		windows.CloseHandle(t.job)
		windows.ClosePseudoConsole(t.console)
		return nil, errors.Join(err, t.in.Close(), t.out.Close())
	}
	windows.CloseHandle(info.Thread)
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

// State returns "" for the shell's folder, which Windows does not tell another process, when
// the shell runs alone. A process the shell started may run in front or behind; which one
// the job does not say, so any of them makes the terminal busy.
func (t *Terminal) State() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job == 0 {
		return "", errors.New("셸이 끝남")
	}
	var a accounting
	if err := windows.QueryInformationJobObject(t.job, windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil); err != nil {
		return "", err
	}
	if a.active > 1 {
		return "", fmt.Errorf("%w: 셸이 띄운 프로세스 %d개 (앞에서 도는지 뒤에서 도는지 가릴 수 없어 입력하지 않음)", ErrTerminalBusy, a.active-1)
	}
	return "", nil
}

func (t *Terminal) release() error {
	err := windows.TerminateJobObject(t.job, 1)
	<-t.done
	t.mu.Lock()
	defer t.mu.Unlock()
	err = errors.Join(err, windows.CloseHandle(t.job), t.in.Close(), t.out.Close())
	t.job = 0
	return err
}
