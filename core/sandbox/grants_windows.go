package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

func srtRuntimeDir() (string, error) {
	shim, err := exec.LookPath("srt.cmd")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(shim), "node_modules", "@anthropic-ai", "sandbox-runtime"), nil
}

func normalizedRoot(path string) string {
	path = fileio.NormalizedPath(path)
	if unc, ok := strings.CutPrefix(path, `\\?\unc\`); ok {
		return `\\` + unc
	}
	return strings.TrimPrefix(path, `\\?\`)
}

func underRoot(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+`\`)
}

// ForgetUnder removes kept write grants at or below dirs, including deleted roots.
// Call it after closing all sessions using those directories.
func ForgetUnder(ctx context.Context, dirs ...string) error {
	bases, err := roots(dirs)
	if err != nil || len(bases) == 0 {
		return err
	}
	if err := forgetWhere(ctx, func(path string) bool {
		return slices.ContainsFunc(bases, func(base string) bool { return underRoot(path, base) })
	}); err != nil {
		return fmt.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
	}
	return nil
}

// Forget removes the kept write grants of exactly dirs, leaving grants below them.
func Forget(ctx context.Context, dirs ...string) error {
	bases, err := roots(dirs)
	if err != nil || len(bases) == 0 {
		return err
	}
	if err := forgetWhere(ctx, func(path string) bool { return slices.Contains(bases, path) }); err != nil {
		return fmt.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
	}
	return nil
}

// ForgetStale releases this console's conversation grants and grants on its
// vanished Task folders. Detached Task processes may still use existing folders.
func ForgetStale(ctx context.Context, home string, repos ...string) error {
	bases, err := roots(repos)
	if err != nil {
		return err
	}
	set := make(map[string]bool, len(bases))
	for _, base := range bases {
		set[base] = true
	}
	boxes := normalizedRoot(filepath.Join(home, "sandbox"))
	work := normalizedRoot(filepath.Join(home, "theora-work"))
	err = forgetWhere(ctx, func(path string) bool {
		if set[path] || underRoot(path, boxes) {
			return true
		}
		if !underRoot(path, work) {
			return false
		}
		_, err := os.Lstat(path)
		return errors.Is(err, fs.ErrNotExist)
	})
	// Without srt installed no grant can exist.
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("srt 쓰기 권한 (%s, 저장소 %q): %w", home, repos, err)
	}
	return nil
}

func roots(dirs []string) ([]string, error) {
	var bases []string
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("expected an absolute cleanup directory: %q", dir)
		}
		bases = append(bases, normalizedRoot(dir))
	}
	return bases, nil
}

func forgetWhere(ctx context.Context, match func(path string) bool) error {
	pkg, err := srtRuntimeDir()
	if err != nil {
		return err
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		return fmt.Errorf("unsupported srt-win architecture: %s", runtime.GOARCH)
	}
	exe := filepath.Join(pkg, "vendor", "srt-win", arch, "srt-win.exe")
	out, stderr, err := runSRTWin(ctx, exe, "status")
	if err != nil {
		return fmt.Errorf("srt-win status: %w: %s%s", err, stderr, out)
	}
	var status struct {
		User struct {
			Grants struct{ Roots []string } `json:"persistent_grants"`
		}
	}
	if err := json.Unmarshal(out, &status); err != nil || status.User.Grants.Roots == nil {
		return fmt.Errorf("invalid srt-win status (expected user.persistent_grants.roots): %s%s", stderr, out)
	}
	var roots []string
	for _, root := range status.User.Grants.Roots {
		if match(normalizedRoot(root)) {
			roots = append(roots, root)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	return forgetRoots(ctx, exe, roots)
}

func runSRTWin(ctx context.Context, exe string, args ...string) ([]byte, string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	return out, stderr.String(), err
}

func forgetRoots(ctx context.Context, exe string, roots []string) error {
	args := append([]string{"acl", "forget", "--json"}, roots...)
	out, stderr, err := runSRTWin(ctx, exe, args...)
	// A long-running Task can accumulate more paths than fit on one Windows command line.
	if errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE) && len(roots) > 1 {
		mid := len(roots) / 2
		return errors.Join(forgetRoots(ctx, exe, roots[:mid]), forgetRoots(ctx, exe, roots[mid:]))
	}
	if err != nil {
		return fmt.Errorf("srt-win acl forget %q: %w: %s%s", roots, err, stderr, out)
	}
	var results []struct{ Path, Status string }
	if err := json.Unmarshal(out, &results); err != nil || len(results) != len(roots) {
		return fmt.Errorf("invalid srt-win acl forget results for %q: %s%s", roots, stderr, out)
	}
	for _, result := range results {
		if result.Status != "removed" && result.Status != "absent" {
			err = errors.Join(err, fmt.Errorf("srt-win acl forget %q: %s", result.Path, result.Status))
		}
	}
	return err
}
