package main_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func hasDesktopShell() bool { return windows.GetShellWindow() != 0 }

func childPID(t *testing.T, parent int, exe string, skip int) int {
	t.Helper()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := windows.CloseHandle(snap); err != nil {
			t.Error(err)
		}
	}()
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if int(item.ParentProcessID) == parent && int(item.ProcessID) != skip && windows.UTF16ToString(item.ExeFile[:]) == filepath.Base(exe) {
			return int(item.ProcessID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		t.Fatal(err)
	}
	return 0
}

// Apply the test console's job limits before it starts its watcher.
// The external test runner may also have inherited an ignored Ctrl-C.
func prepareCLIProcess() {
	windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler").Call(0, 0)
	if len(os.Args) < 2 || os.Args[1] != "console" {
		return
	}
	name := os.Getenv("THEORA_TEST_CONSOLE_JOB")
	if name == "" {
		return
	}
	job, err := windows.CreateJobObject(nil, windows.StringToUTF16Ptr(name))
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		panic(err)
	}
	defer windows.CloseHandle(job)
	if err = windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		panic(err)
	}
}

// Use a private hidden console so a window close never targets the test runner.
func privateConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
}

func closeConsoleWindow(t *testing.T, pid int) error {
	const send = `
$ErrorActionPreference = "Stop"
Add-Type -Name Terminal -Namespace Test -MemberDefinition '
[DllImport("kernel32.dll")] public static extern bool FreeConsole();
[DllImport("kernel32.dll")] public static extern bool AttachConsole(uint pid);
[DllImport("kernel32.dll")] public static extern IntPtr GetConsoleWindow();
[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr window, uint message, IntPtr w, IntPtr l);'
[Test.Terminal]::FreeConsole() | Out-Null
if (![Test.Terminal]::AttachConsole(%d)) { exit 1 }
$window = [Test.Terminal]::GetConsoleWindow()
[Test.Terminal]::FreeConsole() | Out-Null
if (!$window -or ![Test.Terminal]::PostMessage($window, 0x0010, 0, 0)) { exit 1 }`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", fmt.Sprintf(send, pid))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("close console: %w: %s", err, out)
	}
	return nil
}

// Send Ctrl-C only to the detached harness's private console.
func interruptRun(t *testing.T, pid int) error {
	const send = `$ErrorActionPreference = "Stop"
Add-Type -Name Terminal -Namespace Test -MemberDefinition '
[DllImport("kernel32.dll")] public static extern bool FreeConsole();
[DllImport("kernel32.dll")] public static extern bool AttachConsole(uint pid);
[DllImport("kernel32.dll")] public static extern bool SetConsoleCtrlHandler(IntPtr handler, bool ignore);
[DllImport("kernel32.dll")] public static extern bool GenerateConsoleCtrlEvent(uint signal, uint group);'
[Test.Terminal]::FreeConsole() | Out-Null
if (!([Test.Terminal]::AttachConsole(%d) -and [Test.Terminal]::SetConsoleCtrlHandler([IntPtr]::Zero,$true) -and [Test.Terminal]::GenerateConsoleCtrlEvent(0,0))) { exit 1 }`
	script := filepath.Join(testdir.New(t), "interrupt.ps1")
	testdir.Write(t, script, fmt.Sprintf(send, pid))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// Match the sandbox monitor: transfers and other I/O (including ACL
// changes) count, not processor time or the number of live processes.
func transfers(io windows.IO_COUNTERS) uint64 {
	return io.ReadTransferCount + io.WriteTransferCount + io.OtherTransferCount + io.OtherOperationCount
}

func processActivity(proc *os.Process) processIO {
	query := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIoCounters")
	return func() (uint64, error) {
		var io windows.IO_COUNTERS
		var queryErr error
		err := proc.WithHandle(func(h uintptr) {
			if ok, _, e := query.Call(h, uintptr(unsafe.Pointer(&io))); ok == 0 {
				queryErr = e
			}
		})
		if errors.Is(err, os.ErrProcessDone) {
			return 0, nil
		}
		return transfers(io), errors.Join(err, queryErr)
	}
}

// The console job retains the detached run even after its parent exits.
func runActivity(c *testConsole, _ *os.Process) processIO { return c.activity }

type processTree struct {
	job      windows.Handle
	activity processIO
}

// Hold independent handles: a detached Task can outlive cmd.Wait.
// The console and its private Windows console host both do I/O while idle.
func (tree processTree) consoleActivity(t *testing.T, console, _ *os.Process) processIO {
	t.Helper()
	root, err := os.FindProcess(console.Pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Release() })
	ignore := []processIO{processActivity(root)}
	if host := pinChild(t, console.Pid, "conhost.exe", 0); host != nil {
		t.Cleanup(func() { host.Release() })
		// A host started before job assignment is not in the total.
		var member int32
		var queryErr error
		err := host.WithHandle(func(h uintptr) {
			ok, _, e := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob").Call(h, uintptr(tree.job), uintptr(unsafe.Pointer(&member)))
			if ok == 0 {
				queryErr = e
			}
		})
		if err := errors.Join(err, queryErr); err != nil {
			t.Fatal(err)
		}
		if member != 0 {
			ignore = append(ignore, processActivity(host))
		}
	}
	return func() (uint64, error) {
		total, err := tree.activity()
		if err != nil {
			return 0, err
		}
		for _, sample := range ignore {
			n, err := sample()
			if err != nil {
				return 0, err
			}
			total -= n
		}
		return total, nil
	}
}

func jobActivity(job windows.Handle) processIO {
	return func() (uint64, error) {
		var accounting struct {
			user, kernel, periodUser, periodKernel int64
			faults, processes, active, terminated  uint32
			io                                     windows.IO_COUNTERS
		}
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAndIoAccountingInformation,
			uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		return transfers(accounting.io), err
	}
}

func waitHandle(handle uintptr) error {
	_, err := windows.WaitForSingleObject(windows.Handle(handle), windows.INFINITE)
	return err
}

func processForgetLockedGrants(home, repo string) error {
	return sandbox.ForgetUnder(context.Background(), sandbox.DefaultStall, home, repo)
}

// KILL_ON_JOB_CLOSE in the product starts terminating workers when the console dies.
// The parent process handle can signal before those workers release their directories.
// This outer job observes their actual exit, including descendants of nested worker jobs.
// endWithTest has nothing to add: the job the test process is in (testdir) ends the child.
func endWithTest(*exec.Cmd) {}

func trackProcessTree(t *testing.T, console *os.Process) (processTree, func()) {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(job); err != nil {
			t.Error(err)
		}
	})
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(port); err != nil {
			t.Error(err)
		}
	})
	association := struct {
		Key  uintptr
		Port windows.Handle
	}{Port: port}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation, uintptr(unsafe.Pointer(&association)), uint32(unsafe.Sizeof(association))); err != nil {
		t.Fatal(err)
	}
	var assignErr error
	err = console.WithHandle(func(h uintptr) { assignErr = windows.AssignProcessToJobObject(job, windows.Handle(h)) })
	if err := errors.Join(err, assignErr); err != nil {
		t.Fatal(err)
	}
	activity := jobActivity(job)
	return processTree{job, activity}, func() {
		t.Helper()
		const activeProcessZero = 4 // JOB_OBJECT_MSG_ACTIVE_PROCESS_ZERO
		err := waitWindowsEvent(activity, func(ms uint32) (bool, error) {
			var msg uint32
			var key uintptr
			var pid *windows.Overlapped
			err := windows.GetQueuedCompletionStatus(port, &msg, &key, &pid, ms)
			return msg == activeProcessZero, err
		})
		if err != nil {
			t.Errorf("waiting for console %d and its children to exit: %v", console.Pid, err)
		}
	}
}

// Native waits already supply a timeout. Inspect the same job only when
// that timeout expires, without leaving a goroutine on a closing handle.
func waitWindowsEvent(activity processIO, wait func(uint32) (bool, error)) error {
	previous, err := activity()
	if err != nil {
		return err
	}
	for {
		done, err := wait(uint32((30 * time.Second).Milliseconds()))
		if errors.Is(err, windows.WAIT_TIMEOUT) {
			now, sampleErr := activity()
			if sampleErr != nil {
				return sampleErr
			}
			if now != previous {
				previous = now
				continue
			}
		}
		if err != nil || done {
			return err
		}
	}
}

// waitProcessEnd fails the test if process pid has not ended within 30 seconds.
func waitProcessEnd(t *testing.T, pid int) {
	t.Helper()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return // it has ended and its handles are closed
	}
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if event, err := windows.WaitForSingleObject(h, 30000); err != nil || event != windows.WAIT_OBJECT_0 {
		t.Fatalf("process %d still runs: %d %v", pid, event, err)
	}
}
