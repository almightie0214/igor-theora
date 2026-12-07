package testdir

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// SRT serializes tests that share the machine's srt proxy ports.
func SRT(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("srt.cmd"); err != nil {
		t.Skipf("npm srt unavailable: %v", err)
	}
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "theora-srt-test.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	h := windows.Handle(f.Fd())
	var offset windows.Overlapped
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &offset); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.UnlockFileEx(h, 0, 1, 0, &offset); err != nil {
			t.Error(err)
		}
	})
	// Under the lock no other srt test runs, so a higher count is this test's leftover grant.
	before := grantCount(t)
	t.Cleanup(func() {
		if after := grantCount(t); after > before {
			t.Errorf("srt persistent write grants left: %d → %d", before, after)
		}
	})
}

var recorded = regexp.MustCompile(`records (\d+) persistent write grant`)

// grantCount counts the persistent write grants srt-win records for this account.
// Where it cannot list their roots, srt-win still states their number in the reason.
func grantCount(t *testing.T) int {
	t.Helper()
	var status struct {
		User struct {
			Grants struct {
				Roots         []string
				State, Reason string
			} `json:"persistent_grants"`
		}
	}
	srtStatus(t, &status)
	g := status.User.Grants
	if m := recorded.FindStringSubmatch(g.Reason); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		return max(n, len(g.Roots))
	}
	if g.State == "unknown" {
		t.Fatalf("srt-win grant count unknown: %s", g.Reason)
	}
	return len(g.Roots)
}

func srtStatus(t *testing.T, v any) {
	t.Helper()
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		t.Fatal(err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	exe := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	out, err := exec.Command(exe, "status").Output() // also runs in cleanup, after t.Context ends
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, v); err != nil {
		t.Fatal(err)
	}
}

// KeptRoots reads srt-win's records independently of the sandbox cleanup code.
func KeptRoots(t *testing.T, dir string) []string {
	t.Helper()
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	srtStatus(t, &status)
	var roots []string
	for _, root := range status.User.Grants.Roots {
		path := strings.TrimPrefix(root, `\\?\`)
		if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
			roots = append(roots, path)
		}
	}
	return roots
}
