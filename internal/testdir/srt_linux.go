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
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): %v", err)
	}
	// The worker request channel needs a Unix stream socket before srt starts.
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): socket(AF_UNIX, SOCK_STREAM): %v", err)
	}
	if err := unix.Close(fd); err != nil {
		t.Fatal(err)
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
