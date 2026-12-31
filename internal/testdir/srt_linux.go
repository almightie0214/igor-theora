package testdir

import (
	"fmt"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

// Linux srt keeps no persistent write grants.
func leftGrants(map[string]string) error { return nil }
func CheckKeptRepo(*testing.T, string)   {}

func srtAvailability() error {
	if _, err := exec.LookPath("theora-srt"); err != nil {
		return err
	}
	// The worker request channel needs a Unix stream socket before srt starts.
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("socket(AF_UNIX, SOCK_STREAM): %w", err)
	}
	return unix.Close(fd)
}
