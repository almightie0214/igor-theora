package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

func main() {
	// The elevated call must never open a home or start the console.
	if len(os.Args) == 5 && os.Args[1] == sandbox.GrantFolderCommand {
		if err := sandbox.GrantFolder(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			if code, ok := errors.AsType[syscall.Errno](err); ok {
				os.Exit(int(code))
			}
			os.Exit(1)
		}
		return
	}
	runCLI()
}

const workerName = "theora-worker.exe"

func detach(cmd *exec.Cmd) {
	// Give the independent run and its CLI children one hidden console.
	// A console-less run makes each child allocate its own console host.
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

func lockConsoleStartup(f *os.File) error {
	region := windows.Overlapped{Offset: 512}
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region)
}
