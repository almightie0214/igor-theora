package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGitNetworkCommandsSkipLock(t *testing.T) {
	r, dir, _ := repository(t)
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "push", remote, "main")
	unlock, err := r.refs.lock.Lock(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, args := range [][]string{{"fetch", "--", remote, "main"}, {"push", "--", remote, "main"}, {"ls-remote", "--", remote, "refs/heads/main"}} {
		ctx, cancel := lockContext()
		_, _, err := r.executeCommand(ctx, dir, nil, nil, outputLimit, args...)
		cancel()
		if err != nil {
			t.Fatalf("network command waited for lock: %v: %v", args, err)
		}
	}
}

func TestGitNetworkConfigDisablesWriters(t *testing.T) {
	r, dir, _ := repository(t)
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "push", remote, "main")
	for _, args := range [][]string{{"fetch", "--", remote, "main"}, {"push", "--", remote, "main"}, {"ls-remote", "--", remote}} {
		result, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, args...)
		if err != nil {
			t.Fatal(err)
		}
		for _, setting := range []string{"fetch.writeCommitGraph=false", "fetch.bundleURI=", "fetch.recurseSubmodules=false", "gc.auto=0", "maintenance.auto=false", "core.fsmonitor=false"} {
			if !slices.Contains(result.Argv, setting) {
				t.Fatalf("executed argv lacks %s: %v", setting, result.Argv)
			}
		}
		if slices.Contains(result.Argv, "-u") || slices.Contains(result.Argv, "--prune") {
			t.Fatal(result.Argv)
		}
	}
}

func TestGitReadDiffNoTextconv(t *testing.T) {
	r, dir, _ := repository(t)
	put(t, dir, ".gitattributes", "file diff=private\n")
	put(t, dir, "file", "next\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "change")
	gitTest(t, dir, "config", "diff.private.textconv", "git nonexistent-text-command")
	gitTest(t, dir, "config", "diff.private.cachetextconv", "true")
	gitTest(t, dir, "config", "diff.external", "git nonexistent-external-command")
	for _, args := range [][]string{{"diff", "HEAD^", "HEAD"}, {"diff", "--cached"}, {"show", "HEAD"}, {"log", "-p", "-1"}} {
		result, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, args...)
		if err != nil {
			t.Fatalf("converter or external diff ran: %v", err)
		}
		for _, flag := range []string{"--no-textconv", "--no-ext-diff"} {
			if !slices.Contains(result.Argv, flag) {
				t.Fatal("executed argv lacks flag", result.Argv)
			}
		}
	}
	refs, err := r.Local(context.Background(), dir, "for-each-ref", "refs/notes/textconv")
	if err != nil || refs != "" {
		t.Fatal("text conversion wrote notes", refs, err)
	}
	if _, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, "show", "--textconv", "HEAD"); err == nil {
		t.Fatal("fixture did not exercise a failing converter")
	}
}

func TestGitDiffPathOperandsAreNotRevisions(t *testing.T) {
	r, dir, _ := repository(t)
	put(t, dir, "second", "worktree contents\n")
	// With no separator Git can otherwise reinterpret two filenames as
	// worktree paths. Read-class execution must require actual revisions.
	result, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, "diff", "file", "second")
	if err == nil || result.Stdout != "" || !slices.Contains(result.Argv, "--") {
		t.Fatal(result, err)
	}
}

func TestGitFsmonitorDisabled(t *testing.T) {
	r, dir, _ := repository(t)
	gitTest(t, dir, "config", "core.fsmonitor", "git nonexistent-fsmonitor-command")
	for _, args := range [][]string{{"status", "--porcelain"}, {"rev-parse", "HEAD"}} {
		result, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, args...)
		if err != nil || !slices.Contains(result.Argv, "core.fsmonitor=false") {
			t.Fatal(result, err)
		}
	}
	for key, want := range map[string]string{"core.fsmonitor": "false", "gc.auto": "0", "maintenance.auto": "false"} {
		out, err := r.Local(context.Background(), dir, "config", "--get", key)
		if err != nil || strings.TrimSpace(out) != want {
			t.Fatalf("effective %s=%q: %v", key, out, err)
		}
	}
}

func TestGitReaderOptionalLocks(t *testing.T) {
	r, dir, _ := repository(t)
	trace := filepath.Join(t.TempDir(), "trace.json")
	_, _, err := r.executeCommand(context.Background(), dir, nil, []string{"GIT_TRACE2_EVENT=" + trace, "GIT_TRACE2_ENV_VARS=GIT_OPTIONAL_LOCKS"}, outputLimit, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		var event struct{ Param, Value string }
		if json.Unmarshal([]byte(line), &event) == nil && event.Param == "GIT_OPTIONAL_LOCKS" && event.Value == "0" {
			return
		}
	}
	t.Fatal("reader did not receive GIT_OPTIONAL_LOCKS=0", string(data))
}

func TestGitErrorCauseNames(t *testing.T) {
	for _, tc := range []struct{ diag, cause string }{
		{"unable to access secret/config", "config_unreadable"},
		{"unknown error occurred while reading the configuration files", "config_unreadable"},
		{"Permission denied", "permission_denied"},
		{"failed commondir", "worktree_incomplete"}, {"failed gitdir", "worktree_incomplete"},
		{"index.lock': File exists", "lock_held"}, {"cannot lock ref", "lock_held"},
		{"bad object", "object_missing"}, {"not a valid object name", "object_missing"}, {"unknown revision", "object_missing"},
		{"not a git repository", "not_repository"}, {"unmatched secret", "unknown"},
	} {
		err := gitCommandError("git log", errors.New("exit status 128"), tc.diag)
		if err.Error() != "git log: exit status 128 (cause: "+tc.cause+")" {
			t.Fatal(err)
		}
	}
	r, _, _ := repository(t)
	empty := t.TempDir()
	result, _, err := r.executeCommand(context.Background(), empty, nil, []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(empty)}, outputLimit, "rev-parse", "HEAD")
	if err == nil || !strings.Contains(err.Error(), "cause: not_repository") || result.Stderr != "" {
		t.Fatal(result, err)
	}
}

func TestGitErrorHidesFilterSecret(t *testing.T) {
	r, dir, _ := repository(t)
	secret := "fake-secret-921734"
	put(t, dir, ".gitattributes", "file filter=private\n")
	put(t, dir, "file", "changed content forces the failing filter\n")
	gitTest(t, dir, "config", "filter.private.clean", "git "+secret)
	gitTest(t, dir, "config", "filter.private.required", "true")
	result, _, err := r.executeCommand(context.Background(), dir, nil, nil, outputLimit, "add", "file")
	var status *exec.ExitError
	if !errors.As(err, &status) || result.Stderr != "" || len(status.Stderr) != 0 || strings.Contains(err.Error(), secret) {
		t.Fatal("filter diagnostic escaped", result, err)
	}
	if !strings.Contains(err.Error(), "cause: unknown") {
		t.Fatal(err)
	}
}

func TestGitLocalRefusesNetwork(t *testing.T) {
	r, dir, _ := repository(t)
	for _, name := range []string{"fetch", "push", "ls-remote"} {
		for _, args := range [][]string{{name}, {"--literal-pathspecs", name}} {
			if _, err := r.Local(context.Background(), dir, args...); err == nil || !strings.Contains(err.Error(), "refuses network") {
				t.Fatal(args, err)
			}
		}
	}
	for _, args := range [][]string{nil, {"--literal-pathspecs"}, {"-c", "alias.send=push", "send"}, {"-C", dir, "fetch"}} {
		if _, err := r.Local(context.Background(), dir, args...); err == nil {
			t.Fatal("accepted global options or empty command", args)
		}
	}
}

// The real Git clean filter is a tiny portable child. Its descendant keeps the
// stderr pipe open after Git is canceled, exercising exec.Cmd.WaitDelay.
const stuckFilterProgram = `package main
import("os"; "os/exec"; "time")
func main() {
 if len(os.Args)>1 && os.Args[1]=="descendant" { time.Sleep(12*time.Second); return }
 cmd:=exec.Command(os.Args[0], "descendant")
 cmd.Stdout=os.Stdout; cmd.Stderr=os.Stderr
 if err:=cmd.Start(); err!=nil { panic(err) }
 if err:=os.WriteFile(os.Args[1], []byte("started"), 0600); err!=nil { panic(err) }
 time.Sleep(12*time.Second)
}
`

// A bounded child may outlive WaitDelay. Wait for its executable to become
// removable on hosts that keep running executables open, before TempDir cleanup.
func removeFilter(t *testing.T, binary string) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	for {
		err := os.Remove(binary)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Error("filter executable still in use", err)
			return
		}
	}
}

func TestGitStuckCommandReleasesLock(t *testing.T) {
	r, dir, _ := repository(t)
	tools := t.TempDir()
	source, binary := filepath.Join(tools, "filter.go"), filepath.Join(tools, "filter.exe")
	put(t, tools, "filter.go", stuckFilterProgram)
	if out, err := exec.Command("go", "build", "-o", binary, source).CombinedOutput(); err != nil {
		t.Fatalf("build filter: %v\n%s", err, out)
	}
	t.Cleanup(func() { removeFilter(t, binary) })
	marker := filepath.Join(tools, "started")
	// Git invokes filters via its shell on both supported hosts; use slash paths.
	gitTest(t, dir, "config", "filter.stuck.clean", "\""+filepath.ToSlash(binary)+"\" \""+filepath.ToSlash(marker)+"\"")
	gitTest(t, dir, "config", "filter.stuck.required", "true")
	put(t, dir, ".gitattributes", "file filter=stuck\n")
	put(t, dir, "file", "changed content forces the clean filter\n")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	start := time.Now()
	go func() { _, err := r.Local(ctx, dir, "add", "file"); done <- err }()
	// Observe the external filter start before canceling. Poll only fixture I/O,
	// not admission ordering; the production command is now holding the lock.
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatal("filter did not start", err)
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("filter start timeout")
		}
	}
	// An earlier caller deadline still bounds the process and pipe-drain wait.
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "cause: timeout") {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("WaitDelay did not end the stuck Git command")
	}
	if time.Since(start) < 5*time.Second {
		t.Fatal("fixture did not keep the output pipe open")
	}
	next, stop := lockContext()
	defer stop()
	if _, err := r.Local(next, dir, "rev-parse", "HEAD"); err != nil {
		t.Fatal("stuck writer retained lock", err)
	}
}
