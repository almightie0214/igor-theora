package testdir

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// SRT serializes the sandbox and task integration tests in this checkout.
func SRT(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("srt"); err != nil {
		t.Skipf("npm srt unavailable: %v", err)
	}
	dir, err := baseDir()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "srt-test.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
}

// KeptRoots is empty: Linux srt keeps no write grants.
func KeptRoots(*testing.T, string) []string { return nil }
