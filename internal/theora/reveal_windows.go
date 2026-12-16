package theora

import (
	"os/exec"
	"syscall"
)

func (a *consoleAPI) openFileManager(path string) (error, error) {
	return openForUser(a.inApp, func() *exec.Cmd {
		cmd := exec.Command("explorer.exe")
		// Explorer requires the quotes around the path only, after the comma.
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
		return cmd
	})
}

func OpenBrowser(href string) (warning, err error) {
	return openForUser(true, func() *exec.Cmd { return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", href) })
}

func openForUser(inApp bool, command func() *exec.Cmd) (warning, err error) {
	start := func(flags uint32) error {
		cmd := command()
		if cmd.SysProcAttr == nil {
			cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		cmd.SysProcAttr.CreationFlags |= flags
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	if !inApp {
		return nil, start(0)
	}
	return startOutsideJob(start)
}
