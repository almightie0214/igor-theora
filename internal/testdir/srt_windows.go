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
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"golang.org/x/sys/windows"
)

// SRT runs one srt test at a time on this machine: at its end a test checks
// that srt keeps no persistent write grant it did not have before, and grants
// of another srt test running meanwhile would show up there.
func SRT(t *testing.T) {
	t.Helper()
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): %v", err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	exe := filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	if _, err := srtStatus(exe); err != nil {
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
	before := keptRoots(t, exe)
	t.Cleanup(func() {
		for _, root := range keptRoots(t, exe) {
			if !slices.Contains(before, root) {
				t.Errorf("srt persistent write grant left: %s", root)
				if err := sandbox.Forget(context.Background(), root); err != nil {
					t.Errorf("remove srt write grant %s: %v", root, err)
				}
			}
		}
	})
}

// srtStatus reads the real sandbox status and includes its diagnostic on failure.
func srtStatus(exe string) ([]byte, error) {
	cmd := exec.Command(exe, "status")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("srt-win status: %w\n%s\n%s", err, out, stderr.Bytes())
	}
	return out, nil
}

// keptRoots lists persistent grants belonging to temporary homes in the active test base.
func keptRoots(t *testing.T, exe string) []string {
	t.Helper()
	out, err := srtStatus(exe)
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil {
		t.Fatalf("srt-win status: %v: %s", err, out)
	}
	dir, err := baseDir()
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, root := range status.User.Grants.Roots {
		root = strings.TrimPrefix(root, `\\?\`)
		if rel, err := filepath.Rel(dir, root); err == nil && filepath.IsLocal(rel) && strings.HasPrefix(rel, scratchPrefix) {
			roots = append(roots, root)
		}
	}
	return roots
}
