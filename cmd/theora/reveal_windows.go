package main

import (
	"errors"
	"os/exec"
	"syscall"
)

func reveal(path string) error {
	cmd := exec.Command("explorer.exe")
	// Explorer requires the quotes around the path only, after the comma.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return nil
	}
	return err
}
