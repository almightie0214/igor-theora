package gitops

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func TestUpstreamAndPush(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	remote, ok, err := r.Upstream(ctx, "main")
	if err != nil || ok || remote != "" {
		t.Fatalf("no upstream: %q %v %v", remote, ok, err)
	}
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	// A slash in the remote name rules out splitting the abbreviated ref.
	gitTest(t, dir, "remote", "add", "team/origin", bare)
	gitTest(t, dir, "push", "-u", "team/origin", "main")
	remote, ok, err = r.Upstream(ctx, "main")
	if err != nil || !ok || remote != "team/origin" {
		t.Fatalf("configured upstream: %q %v %v", remote, ok, err)
	}
	put(t, dir, "file", "published\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-m", "publish update")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	if err := r.Push(ctx, remote, "main"); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/main"); got != head || got == base {
		t.Fatalf("remote head=%s, want %s", got, head)
	}
	gitTest(t, dir, "branch", "unpublished")
	if remote, ok, err := r.Upstream(ctx, "unpublished"); err != nil || ok || remote != "" {
		t.Fatalf("unpublished upstream: %q %v %v", remote, ok, err)
	}
}

func TestPushEnvironmentReadsSystemConfig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		extra []string
		want  string
	}{{nil, "GIT_CONFIG_NOSYSTEM=1"}, {pushEnvironment(), "GIT_CONFIG_NOSYSTEM=0"}} {
		cmd := exec.Command("git")
		cmd.Env = gitEnvironment(tc.extra)
		var got []string
		for _, entry := range cmd.Environ() {
			if strings.HasPrefix(entry, "GIT_CONFIG_NOSYSTEM=") {
				got = append(got, entry)
			}
		}
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("extra %v: %v, want %s", tc.extra, got, tc.want)
		}
	}
}

func TestPushRejectsNonFastForward(t *testing.T) {
	t.Parallel()
	r, dir, head := repository(t)
	ctx := context.Background()
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	gitTest(t, dir, "remote", "add", "origin", bare)
	if err := r.Push(ctx, "origin", "main"); err != nil {
		t.Fatal(err)
	}
	// Move the remote independently; publication must not overwrite its commit.
	other := gitTest(t, bare, "commit-tree", head+"^{tree}", "-p", head, "-m", "remote change")
	gitTest(t, bare, "update-ref", "refs/heads/main", other, head)
	err := r.Push(ctx, "origin", "main")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("expected non-fast-forward rejection: %v", err)
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/main"); got != other {
		t.Fatalf("rejected push changed remote: %s", got)
	}
}

func TestPushAndUpstreamRejectInvalidInput(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	for _, branch := range []string{"", "main:other", "+main", "main..other"} {
		if _, _, err := r.Upstream(ctx, branch); err == nil {
			t.Errorf("Upstream accepted %q", branch)
		}
		if err := r.Push(ctx, "origin", branch); err == nil {
			t.Errorf("Push accepted %q", branch)
		}
	}
	if err := r.Push(ctx, "", "main"); err == nil {
		t.Fatal("accepted empty remote")
	}
	if err := r.Push(ctx, "--all", "main"); err == nil {
		t.Fatal("accepted option as remote")
	}
	gitTest(t, dir, "config", "branch.main.remote", "origin")
	gitTest(t, dir, "config", "branch.main.merge", "refs/heads/main")
	gitTest(t, dir, "config", "remote.origin.url", "missing-remote")
	gitTest(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if _, ok, err := r.Upstream(ctx, "main"); err == nil || ok {
		t.Fatalf("unresolvable upstream: ok=%v err=%v", ok, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := r.Upstream(ctx, "main"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := r.Push(ctx, "origin", "main"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGitPushCommitToBranch(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	gitTest(t, dir, "remote", "add", "origin", bare)
	if err := r.PushCommit(ctx, "origin", base, "theora-release"); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/theora-release"); got != base {
		t.Fatalf("created head=%s, want %s", got, base)
	}
	child := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "child")
	if err := r.PushCommit(ctx, "origin", child, "theora-release"); err != nil {
		t.Fatal(err)
	}
	other := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "other")
	if err := r.PushCommit(ctx, "origin", other, "theora-release"); err == nil {
		t.Fatal("accepted non-fast-forward commit")
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/theora-release"); got != child {
		t.Fatalf("remote head=%s, want %s", got, child)
	}
	if got := gitTest(t, dir, "for-each-ref", "refs/heads/theora-release"); got != "" {
		t.Fatalf("created local ref: %s", got)
	}
	for _, branch := range []string{"", "main:other", "main..other"} {
		if err := r.PushCommit(ctx, "origin", child, branch); err == nil {
			t.Fatalf("accepted invalid branch %q", branch)
		}
	}
	t.Run("invalid input without git", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		for _, tc := range []struct{ remote, commit, branch string }{
			{"", base, "theora-release"},
			{"origin", "HEAD", "theora-release"},
			{"origin", strings.Repeat("A", 40), "theora-release"},
			{"origin", strings.Repeat("g", 40), "theora-release"},
			{"origin", strings.Repeat("a", 64), "theora-release"},
			{"origin", base, "-main"},
			{"origin", base, "+main"},
		} {
			err := r.PushCommit(ctx, tc.remote, tc.commit, tc.branch)
			if err == nil || errors.Is(err, exec.ErrNotFound) {
				t.Fatalf("validation invoked git or accepted %+v: %v", tc, err)
			}
		}
	})
}

func TestPushArgumentExceptionIsNonForceOnly(t *testing.T) {
	t.Parallel()
	for _, args := range []string{
		`"push", "--", remote, branch`,
		`"push", "--", remote, refspec`,
		`"push", "--force", remote, branch`,
		`"push", "--force-with-lease", remote, branch`,
		`"push", "--", remote, "+main"`,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "probe.go", "package gitops; func probe() { r.run(ctx, r.path, nil, nil, "+args+") }", 0)
		if err != nil {
			t.Fatal(err)
		}
		forbidden := false
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				forbidden = forbidden || forbiddenGitArgument(file, lit, value)
			}
			return true
		})
		want := args != `"push", "--", remote, branch` && args != `"push", "--", remote, refspec`
		if forbidden != want {
			t.Errorf("%s: forbidden=%v, want %v", args, forbidden, want)
		}
	}
}
