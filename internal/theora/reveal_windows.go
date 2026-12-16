package theora

import (
	"os/exec"
	"syscall"
)

func revealCommand(path string) *exec.Cmd {
	cmd := exec.Command("explorer.exe")
	// Explorer requires the quotes around the path only, after the comma.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd
}
