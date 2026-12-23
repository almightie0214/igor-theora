package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/sys/windows"
)

func srtRuntimeDir() (string, error) {
	if config.Tools.SandboxError != "" {
		return "", lang.Errorf("샌드박스를 사용할 수 없습니다. 설치 프로그램을 다시 실행하세요 · %s", config.Tools.SandboxError)
	}
	shim := config.Tools.SRT
	var err error
	if shim == "" {
		shim, err = exec.LookPath("theora-srt.cmd")
	}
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
		return lang.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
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
		return lang.Errorf("srt 쓰기 권한 %q: %w", dirs, err)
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

func nodePath() string {
	if config.Tools.Node != "" {
		return config.Tools.Node
	}
	return "node"
}

func SRTWindowsHelper() (string, error) {
	pkg, err := srtRuntimeDir()
	if err != nil {
		return "", err
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		return "", fmt.Errorf("unsupported srt-win architecture: %s", runtime.GOARCH)
	}
	return filepath.Join(pkg, "vendor", "srt-win", arch, "srt-win.exe"), nil
}

type Registration struct {
	User struct {
		Credentials bool   `json:"cred_present"`
		Installed   int    `json:"marker_version"`
		Required    int    `json:"setup_version"`
		SID         string `json:"marker_user_sid"`
		User        struct {
			SID   string
			Group bool `json:"group_exists"`
		}
		Profile struct{ State string } `json:"profile_grant"`
		Grants  struct {
			State          string
			Roots, Pending []string
		} `json:"persistent_grants"`
	}
	WFP struct {
		Loopback bool `json:"allow_loopback"`
	}
}

// An unelevated user may not be able to inspect all of the network filters.
func ReadRegistration(ctx context.Context, exe string) (Registration, error) {
	var status Registration
	data, stderr, err := runSRTWin(ctx, DefaultStall, exe, "status")
	if err != nil {
		return status, fmt.Errorf("%s status · %w · %s", exe, err, stderr)
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return status, fmt.Errorf("%s status · %w", exe, err)
	}
	return status, nil
}

func (s Registration) Current() bool {
	u := s.User
	return u.Credentials && u.SID != "" && u.SID == u.User.SID && u.User.Group && u.Installed == u.Required && s.WFP.Loopback
}

func (s Registration) CheckVersion() error {
	if s.User.Required == 0 {
		return lang.Errorf("샌드박스 등록 판을 확인할 수 없습니다")
	}
	if s.User.Installed > s.User.Required {
		return lang.Errorf("PC의 샌드박스 등록 판 %d가 지원 판 %d보다 높습니다. 새 Theora 설치 프로그램을 사용하세요", s.User.Installed, s.User.Required)
	}
	return nil
}

func CheckRegistration(ctx context.Context) error {
	err := checkSandbox(ctx)
	if config.Tools.GitError != "" {
		err = errors.Join(err, config.Tools.GitProblem())
	}
	return err
}

func checkSandbox(ctx context.Context) error {
	exe, err := SRTWindowsHelper()
	if err != nil {
		return err
	}
	status, err := ReadRegistration(ctx, exe)
	if err != nil {
		return err
	}
	if err = status.CheckVersion(); err != nil {
		return err
	}
	switch {
	case !status.User.Credentials:
		return lang.Errorf("샌드박스 계정이 등록되지 않았습니다. 셸과 Task를 쓰려면 다시 등록하세요.")
	case !status.Current():
		return lang.Errorf("현재 srt와 Windows 등록 설정이 다릅니다. 셸과 Task를 쓰려면 다시 등록하세요.")
	case status.User.Profile.State != "present":
		return lang.Errorf("프로필 읽기 허용을 확인하지 못했습니다. 프로필에 설치한 명령은 실행되지 않을 수 있습니다.")
	}
	return nil
}

func ProfileGrantArgs(home string) []string {
	args := []string{"profile", "grant", "--json"}
	// Programs is on srt's grant list. Never grant the console token or stores.
	if underRoot(normalizedRoot(home), normalizedRoot(filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"))) {
		for _, path := range config.PrivateDirs(home) {
			args = append(args, "--exclude", path)
		}
	}
	return args
}

// RepairRegistration keeps the profile choice separate from elevation.
func RepairRegistration(ctx context.Context, home string, profile bool) error {
	runtime, err := SRTWindowsHelper()
	if err != nil {
		return err
	}
	if profile {
		return runRegistration(ctx, runtime, ProfileGrantArgs(home))
	}
	admin, err := config.AdminProgram("theora-admin.exe")
	if err != nil {
		return err
	}
	if _, err = MatchingAdminHelper(runtime); err != nil {
		return err
	}
	code, err := runElevated(admin, []string{"admin", "register", string(config.Language(home))}, filepath.Dir(admin))
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.Join(lang.Errorf("%s 등록 실패 · 종료 코드 %d", admin, code), AdminFailure())
	}
	return nil
}

// Different fork releases can share the same Windows setup marker.
func MatchingAdminHelper(runtime string) (string, error) {
	admin, err := config.AdminProgram("srt-win.exe")
	if err != nil {
		return "", err
	}
	a, err := os.ReadFile(runtime)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(admin)
	if err != nil {
		return "", err
	}
	if sha256.Sum256(a) != sha256.Sum256(b) {
		return "", lang.Errorf("관리자 사본(%s)과 앱의 샌드박스 실행 파일(%s)의 판이 다릅니다. 설치 프로그램을 다시 실행하고 관리자 단계를 승인하세요.", admin, runtime)
	}
	return admin, nil
}

// Admin commands cannot inherit the invoking process's standard error.
func AdminFailure() error {
	dir, err := config.AdminDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "failure.txt")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(errors.New(string(data)), os.Remove(path))
}

// The native public install command does only the machine-wide part.
func (s Registration) RegisterWindows(ctx context.Context, exe string) error {
	if err := s.CheckVersion(); err != nil {
		return err
	}
	args := []string{"install", "--allow-loopback"}
	if s.User.Installed != 0 && !s.WFP.Loopback {
		args = append(args, "--force")
	}
	return runRegistration(ctx, exe, args)
}

func runRegistration(ctx context.Context, exe string, args []string) error {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w · %s", exe, err, out)
	}
	return nil
}

func forgetWhere(ctx context.Context, stall time.Duration, match func(path string) bool) error {
	exe, err := SRTWindowsHelper()
	if err != nil {
		return err
	}
	out, stderr, err := runSRTWin(ctx, stall, exe, "status")
	if err != nil {
		return fmt.Errorf("srt-win status: %w: %s%s", err, stderr, out)
	}
	var status Registration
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
	return forgetRoots(ctx, stall, exe, roots)
}

func runSRTWin(ctx context.Context, stall time.Duration, exe string, args ...string) ([]byte, string, error) {
	var out, stderr bytes.Buffer
	cmd := exec.Command(exe, args...)
	var size atomic.Uint64
	cmd.Stdout, cmd.Stderr = countedStream{&out, &size}, countedStream{&stderr, &size}
	job, err := startJob(cmd, true)
	if err != nil {
		return nil, "", err
	}
	defer job.close()
	exited := job.exit()
	err = job.watch(ctx, exited, nil, stall, &size, fmt.Errorf("srt-win %s", strings.Join(args, " ")))
	if err != nil {
		return nil, "", err
	}
	return out.Bytes(), stderr.String(), exited.err
}

func forgetRoots(ctx context.Context, stall time.Duration, exe string, roots []string) error {
	args := []string{"acl", "forget", "--json"}
	// The helper's default is the same 20 minutes as DefaultStall.
	if stall != 0 && stall != DefaultStall {
		args = append(args, "--idle-timeout-ms", strconv.FormatInt(stall.Milliseconds(), 10))
	}
	args = append(args, roots...)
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

type forgetResult struct {
	Path, Status, Reason string
	Denials              []deniedPath
	Problems             []string
}

func forgetFailures(roots []string, results []forgetResult, stderr string, failure error) error {
	var problems []error
	for _, result := range results {
		if !slices.Contains(roots, result.Path) || result.Status == "removed" || result.Status == "absent" {
			continue
		}
		fallback := fmt.Errorf("srt-win acl forget %q: %s %s", result.Path, result.Status, result.Reason)
		targets := grantTargets{normalizedRoot(result.Path): {scope: "cleanup"}}
		problems = append(problems, targets.accessError(result.Denials, result.Problems, fallback))
	}
	if len(problems) == 0 && failure != nil {
		return fmt.Errorf("srt-win acl forget %q: %w: %s", roots, failure, stderr)
	}
	return errors.Join(problems...)
}
