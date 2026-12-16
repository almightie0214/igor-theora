package theora

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func revealCommand(path string) *exec.Cmd {
	cmd := exec.Command("explorer.exe")
	// Explorer requires the quotes around the path only, after the comma.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd
}

func OpenBrowser(href string) error {
	return openForUser(exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", href), true)
}

func detachUserProgram(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_BREAKAWAY_FROM_JOB
}
