package testdir

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

// A process that cannot start srt-win (even if theora-srt.cmd is on PATH) cannot
// create grants. Cache only the probe error, so later status failures surface.
var srtAvailability = sync.OnceValue(func() error {
	_, err := srtStatus()
	return err
})

// SRT checks availability and serializes callers in this user's Windows session.
func SRT(t *testing.T) {
	t.Helper()
	if err := srtAvailability(); err != nil {
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): %v", err)
	}
	// A named kernel mutex disappears when the last process closes its handle.
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(`Local\Theora-SRT-tests-` + user.User.Sid.String())
	if err != nil {
		t.Fatal(err)
	}
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(mutex); err != nil {
			t.Error(err)
		}
	})
	// Win32 mutex ownership follows the thread that waited on it.
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	state, err := windows.WaitForSingleObject(mutex, windows.INFINITE)
	if err != nil {
		t.Fatal(err)
	}
	if state != windows.WAIT_OBJECT_0 && state != windows.WAIT_ABANDONED {
		t.Fatalf("srt mutex: %d", state)
	}
	t.Cleanup(func() {
		if err := windows.ReleaseMutex(mutex); err != nil {
			t.Error(err)
		}
	})
}

// srtStatus reads the real sandbox status and includes its diagnostic on failure.
func srtStatus() ([]byte, error) {
	shim, err := exec.LookPath("theora-srt.cmd")
	if err != nil {
		return nil, err
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	exe := filepath.Join(filepath.Dir(shim), "node_modules", "@almightie0214", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	cmd := exec.Command(exe, "status")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("srt-win status: %w\n%s\n%s", err, out, stderr.Bytes())
	}
	return out, nil
}

// CheckKeptRepo verifies the OS-side grant after the worker is gone.
func CheckKeptRepo(t *testing.T, repo string) {
	t.Helper()
	for _, root := range grantRoots(t) {
		if strings.EqualFold(strings.TrimPrefix(root, `\\?\`), repo) {
			return
		}
	}
	t.Fatalf("missing retained srt grant for %s", repo)
}

func grantRoots(t *testing.T) []string {
	t.Helper()
	out, err := srtStatus()
	if err != nil {
		t.Error(err)
		return nil
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil || status.User.Grants.Roots == nil {
		t.Errorf("invalid srt-win status (expected user.persistent_grants.roots): %s", out)
		return nil
	}
	return status.User.Grants.Roots
}

// Check all of this test's directories in one status snapshot, including deleted roots.
func CheckGrants(t *testing.T, dirs []string) {
	t.Helper()
	if srtAvailability() != nil {
		return
	}
	var roots []string
	for _, root := range grantRoots(t) {
		root = strings.TrimPrefix(root, `\\?\`)
		for _, dir := range dirs {
			if rel, err := filepath.Rel(dir, root); err == nil && filepath.IsLocal(rel) {
				t.Errorf("srt persistent write grant left: %s", root)
				roots = append(roots, root)
				break
			}
		}
	}
	if len(roots) > 0 {
		if err := sandbox.Forget(context.Background(), sandbox.DefaultStall, roots...); err != nil {
			t.Errorf("remove srt write grants %q: %v", roots, err)
		}
	}
}
