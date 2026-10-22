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
func startProcess(_ context.Context, cmd *exec.Cmd, low, desktop bool) (func() error, error) {
	if low {
		return nil, fmt.Errorf("low integrity requires Windows")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stop := func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("kill process group: %w", err)
		}
		return nil
	}
	cmd.Cancel = stop
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return stop, nil
}
