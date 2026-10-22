//go:build !windows

package gate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

// startProcess starts cmd in its own process group. desktop is Windows only and
// has no effect here: a login window is not offered on other platforms.
func startProcess(_ context.Context, cmd *exec.Cmd, low, desktop bool) (processGroup, error) {
	if low {
		return processGroup{}, fmt.Errorf("low integrity requires Windows")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	terminate := func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("kill process group: %w", err)
		}
		return nil
	}
	group := processGroup{terminate: terminate, release: func() error { return nil }}
	cmd.Cancel = terminate
	if err := cmd.Start(); err != nil {
		return processGroup{}, err
	}
	return group, nil
}
