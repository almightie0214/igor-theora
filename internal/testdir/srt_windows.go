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
)

// A process that cannot start srt-win (even if theora-srt.cmd is on PATH) cannot
// create grants. Cache only the probe error, so later status failures surface.
var srtAvailability = sync.OnceValue(func() error {
	_, err := srtStatus()
	return err
})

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
	roots, err := grantRoots()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if strings.EqualFold(strings.TrimPrefix(root, `\\?\`), repo) {
			return
		}
	}
	t.Fatalf("missing retained srt grant for %s", repo)
}

func grantRoots() ([]string, error) {
	out, err := srtStatus()
	if err != nil {
		return nil, err
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil || status.User.Grants.Roots == nil {
		return nil, fmt.Errorf("invalid srt-win status (expected user.persistent_grants.roots): %s", out)
	}
	return status.User.Grants.Roots, nil
}

// leftGrants removes the grants left in these directories, also deleted ones, and reports each with the test that owns it.
// One status snapshot serves them all: each starts several processes.
func leftGrants(owners map[string]string) error {
	if len(owners) == 0 || srtAvailability() != nil {
		return nil
	}
	granted, err := grantRoots()
	if err != nil {
		return err
	}
	var roots []string
	var errs []error
	for _, root := range granted {
		root = strings.TrimPrefix(root, `\\?\`)
		for dir, test := range owners {
			if rel, err := filepath.Rel(dir, root); err == nil && filepath.IsLocal(rel) {
				errs = append(errs, fmt.Errorf("%s: srt persistent write grant left: %s", test, root))
				roots = append(roots, root)
				break
			}
		}
	}
	if len(roots) > 0 {
		if err := sandbox.Forget(context.Background(), sandbox.DefaultStall, roots...); err != nil {
			errs = append(errs, fmt.Errorf("remove srt write grants %q: %w", roots, err))
		}
	}
	return errors.Join(errs...)
}
