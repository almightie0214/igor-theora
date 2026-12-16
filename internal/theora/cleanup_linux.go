package theora

import (
	"os/exec"
	"os/signal"
	"syscall"
)

func launchWatcher(exe string) (*cleanupProcess, error) {
	cmd := exec.Command(exe, cleanupCommand)
	detach(cmd)
	return startCleanupProcess(cmd)
}

// A watcher or detached run can outlive the console reading its pipe.
func ignoreBrokenPipe() { signal.Ignore(syscall.SIGPIPE) }
