package testdir

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// SRT serializes tests that share the machine's srt proxy ports.
func SRT(t *testing.T) {
	t.Helper()
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		t.Skipf("npm srt unavailable: %v", err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	exe := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	// One lock per account, whatever TEMP a test package sets: srt's proxy ports are shared.
	local, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(local, "Temp", "theora-srt-test.lock"), os.O_CREATE|os.O_RDWR, 0600)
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
	// Under the lock no other srt test in this checkout runs, so a new root under
	// the test folders is this test's leftover. Other programs' grants do not count.
	dir, err := baseDir()
	if err != nil {
		t.Fatal(err)
	}
	before := keptRoots(t, exe, dir)
	t.Cleanup(func() {
		for _, root := range keptRoots(t, exe, dir) {
			if !slices.Contains(before, root) {
				t.Errorf("srt persistent write grant left: %s", root)
			}
		}
	})
}

// keptRoots lists the persistent write grants under dir that srt-win status reports,
// as the product's cleanup sees them. In state "unknown" status lists no roots; this
// machine shows it while only other programs' older records remain, and turns to
// "present" with the roots as soon as a grant of this build is kept.
func keptRoots(t *testing.T, exe, dir string) []string {
	t.Helper()
	out, err := exec.Command(exe, "status").Output()
	if err != nil {
		t.Fatalf("srt-win status: %v", err)
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil {
		t.Fatalf("srt-win status: %v: %s", err, out)
	}
	var roots []string
	for _, root := range status.User.Grants.Roots {
		root = strings.TrimPrefix(root, `\\?\`)
		if rel, err := filepath.Rel(dir, root); err == nil && filepath.IsLocal(rel) {
			roots = append(roots, root)
		}
	}
	return roots
}
