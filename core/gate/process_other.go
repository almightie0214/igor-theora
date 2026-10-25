//go:build !windows

package gate

import "os/exec"

// HiddenConsole leaves non-Windows process attributes unchanged.
func HiddenConsole(cmd *exec.Cmd) {}
