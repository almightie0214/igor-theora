package theora

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

// handleElevation must run before opening a home or starting the UI.
func handleElevation() {
	if len(os.Args) > 1 && os.Args[1] == sandbox.GrantFolderCommand {
		os.Exit(sandbox.GrantExit(os.Args[2:]))
	}
}

const workerName = "theora-worker.exe"

func grantProgram() string {
	program, err := config.AdminProgram("theora-admin.exe")
	if err != nil {
		return err.Error()
	}
	return program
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
