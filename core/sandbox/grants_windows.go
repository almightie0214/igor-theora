package sandbox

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
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

func srtRuntimeDir() (string, error) {
	shim, err := exec.LookPath("theora-srt.cmd")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(shim), "node_modules", "@almightie0214", "sandbox-runtime"), nil
}

func normalizedRoot(path string) string {
	path = fileio.NormalizedPath(path)
	if unc, ok := strings.CutPrefix(path, `\\?\unc\`); ok {
		return `\\` + unc
	}
	return strings.TrimPrefix(path, `\\?\`)
}

func underRoot(path, root string) bool {
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, `\`)+`\`)
}

// ForgetUnder removes kept write grants at or below dirs, including deleted roots.
// Call it after closing all sessions using those directories.
func ForgetUnder(ctx context.Context, stall time.Duration, dirs ...string) error {
	bases, err := roots(dirs)
	if err != nil || len(bases) == 0 {
		return err
	}
	if err := forgetWhere(ctx, stall, func(path string) bool {
		return slices.ContainsFunc(bases, func(base string) bool { return underRoot(path, base) })
	}); err != nil {
		return fmt.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
	}
	return nil
}

// Forget removes the kept write grants of exactly dirs, leaving grants below them.
func Forget(ctx context.Context, stall time.Duration, dirs ...string) error {
	bases, err := roots(dirs)
	if err != nil || len(bases) == 0 {
		return err
	}
	if err := forgetWhere(ctx, stall, func(path string) bool { return slices.Contains(bases, path) }); err != nil {
		return fmt.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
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

func forgetWhere(ctx context.Context, stall time.Duration, match func(path string) bool) error {
	pkg, err := srtRuntimeDir()
	if err != nil {
		return err
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		return fmt.Errorf("unsupported srt-win architecture: %s", runtime.GOARCH)
	}
	exe := filepath.Join(pkg, "vendor", "srt-win", arch, "srt-win.exe")
	out, stderr, err := runSRTWin(ctx, stall, exe, "status")
	if err != nil {
		return fmt.Errorf("srt-win status: %w: %s%s", err, stderr, out)
	}
	var status struct {
		User struct {
			Capabilities []string
			Grants       struct{ Roots []string } `json:"persistent_grants"`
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
	if !slices.Contains(status.User.Capabilities, "structured-write-dac") {
		return errors.New("권한 회수에는 Theora용 srt 포크 0.0.83-theora.4 이상을 설치해야 합니다")
	}
	return forgetRoots(ctx, stall, exe, roots)
}

func runSRTWin(ctx context.Context, stall time.Duration, exe string, args ...string) ([]byte, string, error) {
	var out, stderr bytes.Buffer
	cmd := exec.Command(exe, args...)
	var size atomic.Uint64
	cmd.Stdout, cmd.Stderr = countedStream{&out, &size}, countedStream{&stderr, &size}
	job, err := startJob(cmd)
	if err != nil {
		return nil, "", err
	}
	defer job.close()
	exited := job.exit()
	err = job.watch(ctx, exited, nil, stall, &size, "srt-win "+strings.Join(args, " "))
	if err != nil {
		return nil, "", err
	}
	return out.Bytes(), stderr.String(), exited.err
}

func forgetRoots(ctx context.Context, stall time.Duration, exe string, roots []string) error {
	args := append([]string{"acl", "forget", "--json"}, roots...)
	out, stderr, err := runSRTWin(ctx, stall, exe, args...)
	// A long-running Task can accumulate more paths than fit on one Windows command line.
	if errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE) && len(roots) > 1 {
		mid := len(roots) / 2
		return errors.Join(forgetRoots(ctx, stall, exe, roots[:mid]), forgetRoots(ctx, stall, exe, roots[mid:]))
	}
	var results []forgetResult
	if parse := json.Unmarshal(out, &results); parse != nil || len(results) < len(roots) {
		if err != nil {
			return fmt.Errorf("srt-win acl forget %q: %w: %s%s", roots, err, stderr, out)
		}
		return fmt.Errorf("invalid srt-win acl forget results for %q: %s%s", roots, stderr, out)
	}
	return forgetFailures(roots, results, stderr, err)
}

type forgetResult struct{ Path, Status, Reason string }

func forgetFailures(roots []string, results []forgetResult, stderr string, failure error) error {
	targets := grantTargets{}
	for _, result := range results {
		if result.Status == "failed" && slices.Contains(roots, result.Path) {
			targets[normalizedRoot(result.Path)] = "cleanup"
		}
	}
	err := targets.forgetDenials(stderr, failure)
	for _, result := range results {
		if !slices.Contains(roots, result.Path) || result.Status == "removed" || result.Status == "absent" {
			continue
		}
		if result.Status == "failed" && targets[normalizedRoot(result.Path)] == "" {
			continue
		}
		err = errors.Join(err, fmt.Errorf("srt-win acl forget %q: %s %s", result.Path, result.Status, result.Reason))
	}
	if err == nil && failure != nil {
		return fmt.Errorf("srt-win acl forget %q: %w: %s", roots, failure, stderr)
	}
	return err
}

func (targets grantTargets) forgetDenials(stderr string, failure error) error {
	exit, ok := errors.AsType[exitStatus](failure)
	if !ok || exit != 27 {
		return nil
	}
	line := strings.TrimSpace(stderr)
	var report struct {
		Code     string
		Denials  []deniedPath
		Problems []string
	}
	if json.Unmarshal([]byte(line[strings.LastIndexByte(line, '\n')+1:]), &report) != nil || report.Code != "acl_write_dac_denied" {
		return nil
	}
	err := targets.accessError(report.Denials, report.Problems, nil)
	for _, d := range report.Denials {
		delete(targets, normalizedRoot(d.Path))
	}
	return err
}
