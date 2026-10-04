package studio

import (
	"bytes"
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func captureGitDiagnostics(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestBoundedGitOutputConsumesWithoutGrowingPastLimit(t *testing.T) {
	out := boundedGitOutput{limit: 4}
	if n, err := out.Write([]byte("abcdef")); err != nil || n != 6 {
		t.Fatal(n, err)
	}
	if string(out.data) != "abcd" || !out.truncated {
		t.Fatal(string(out.data), out.truncated)
	}
}

func TestWorktreeGitWarningDoesNotChangeResults(t *testing.T) {
	c, _ := worktreeFixture(t)
	logs := captureGitDiagnostics(t)
	ctx := context.Background()
	for _, args := range [][]string{
		{"status", "--porcelain=v1", "-z"},
		{"rev-parse", "--verify", "HEAD"},
		{"rev-parse", "--path-format=absolute", "--show-toplevel"},
	} {
		want, err := worktreeCommand(ctx, c.GitRepository, args...)
		if err != nil {
			t.Fatal(err)
		}
		logs.Reset()
		got, err := worktreeCommand(ctx, c.GitRepository, append([]string{"-c", "core.fsync=igor-warning"}, args...)...)
		if err != nil || got != want {
			t.Fatalf("%v: got %q, want %q: %v", args, got, want, err)
		}
		if !strings.Contains(logs.String(), "igor-warning") {
			t.Fatalf("%v: successful warning lost: %s", args, logs)
		}
	}
}

func TestImplementationCaptureWithGitWarnings(t *testing.T) {
	c, port := implementationFixture(t)
	logs := captureGitDiagnostics(t)
	worktreeGit(t, c.Worktree.GitRepository, "config", "core.fsync", "igor-warning")
	ref, err := CaptureImplementation(context.Background(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := ReadImplementation(context.Background(), c.Worktree.GitRepository, ref)
	if err != nil || artifact.Commit != c.Commit || !exactGitOID(ref.Object) {
		t.Fatalf("capture/read: %+v %v", artifact, err)
	}
	if !strings.Contains(logs.String(), "igor-warning") {
		t.Fatal("capture warning lost")
	}
	if err := os.WriteFile(filepath.Join(c.Worktree.Path, "source.txt"), []byte("dirty"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateImplementationCheckout(context.Background(), c.Worktree, c.Commit); err == nil || !strings.Contains(err.Error(), "uncaptured") {
		t.Fatalf("real dirty state accepted: %v", err)
	}
}

func TestWorktreeGitFailurePreservesDiagnostics(t *testing.T) {
	c, _ := worktreeFixture(t)
	logs := captureGitDiagnostics(t)
	out, err := worktreeCommand(context.Background(), c.GitRepository, "-c", "core.fsync=igor-warning", "rev-parse", "--verify", "refs/heads/absent")
	var exit *exec.ExitError
	if out != "" || !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("failed command accepted or cause lost: %q %v", out, err)
	}
	for _, diagnostic := range []string{"igor-warning", "fatal:"} {
		if !strings.Contains(err.Error(), diagnostic) || !strings.Contains(logs.String(), diagnostic) {
			t.Fatalf("diagnostic %q lost: %v; %s", diagnostic, err, logs)
		}
	}
}

// A subprocess provides byte-exact output independently of host Git warnings.
func TestWorktreeGitOutputProcess(t *testing.T) {
	if os.Getenv("THEORA_GIT_OUTPUT_TEST") != "1" {
		return
	}
	os.Stdout.WriteString("  path with spaces\x00\n")
	os.Stderr.WriteString("warning: diagnostic only\n")
	if os.Getenv("THEORA_GIT_OUTPUT_FAIL") == "1" {
		os.Exit(23)
	}
	os.Exit(0)
}

func TestWorktreeGitSeparatesRawOutput(t *testing.T) {
	logs := captureGitDiagnostics(t)
	for _, fail := range []string{"0", "1"} {
		cmd := nativeprocess.Command(os.Args[0], "-test.run=^TestWorktreeGitOutputProcess$")
		cmd.Env = append(os.Environ(), "THEORA_GIT_OUTPUT_TEST=1", "THEORA_GIT_OUTPUT_FAIL="+fail)
		out, err := runWorktreeGit(cmd)
		if string(out) != "  path with spaces\x00\n" || (err != nil) != (fail == "1") {
			t.Fatalf("output or status changed: %q %v", out, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "path with spaces") || !strings.Contains(err.Error(), "diagnostic only")) {
			t.Fatalf("failure evidence lost: %v", err)
		}
	}
	if !strings.Contains(logs.String(), "diagnostic only") {
		t.Fatal("successful diagnostic lost")
	}
}
