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

// A queued watcher can outlive the reader of its ready pipe.
func prepareWatcher() { signal.Ignore(syscall.SIGPIPE) }
