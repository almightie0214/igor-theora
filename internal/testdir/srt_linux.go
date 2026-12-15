package testdir

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"
)

// Linux srt keeps no persistent write grants.
func CheckGrants(*testing.T, []string) {}
func CheckKeptRepo(*testing.T, string) {}

// SRT checks whether this process can launch the sandbox.
func SRT(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("theora-srt"); err != nil {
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
}
