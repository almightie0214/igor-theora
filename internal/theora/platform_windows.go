package theora

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const workerName = "theora-worker.exe"

func systemVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("Windows %d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

func detach(cmd *exec.Cmd) {
	// The independent run and its CLI tools share a hidden console.
	// Each worker gets its own console shared with its shell and MCP children.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
}

func hideInput(stdin *os.File) (func(), error) {
	h := windows.Handle(stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}, nil
	}
	if err := windows.SetConsoleMode(h, mode&^windows.ENABLE_ECHO_INPUT); err != nil {
		return nil, err
	}
	return func() { windows.SetConsoleMode(h, mode) }, nil
}

func lockBarrier(f *os.File) error {
	region := windows.Overlapped{Offset: 512}
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region)
}

// Windows also reports exclusive binds and reserved ranges as access denied.
func portUnavailable(err error) bool {
	return errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, windows.WSAEACCES)
}

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// stayAwake keeps Windows from falling asleep by itself until release, called on the same thread. The screen still turns off.
func stayAwake(context.Context, string) (release func(), err error) {
	const continuous, systemRequired = 0x80000000, 1
	set := kernel32.NewProc("SetThreadExecutionState")
	if before, _, err := set.Call(continuous | systemRequired); before == 0 {
		return nil, err
	}
	return func() { set.Call(continuous) }, nil
}

// pluggedIn takes a PC that cannot tell for one without a battery.
func pluggedIn() bool {
	status := struct {
		line, battery, percent, saver byte
		left, full                    uint32
	}{line: 255}
	kernel32.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&status)))
	return status.line != 0
}
