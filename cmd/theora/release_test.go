package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func releaseProject(t *testing.T, upstream bool) string {
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.ReleaseBranch = "release"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	// No network: remote-tracking refs are populated locally. The checkout
	// always tracks a different branch, so checks must use project.branch.
	gitTest(t, dir, "remote", "add", "origin", t.TempDir())
	gitTest(t, dir, "update-ref", "refs/remotes/origin/topic", "main")
	gitTest(t, dir, "switch", "-c", "topic", "--track", "origin/topic")
	if upstream {
		gitTest(t, dir, "update-ref", "refs/remotes/origin/main", "main")
		gitTest(t, dir, "branch", "--set-upstream-to=origin/main", "main")
	}
	return dir
}

func TestRunRefusesReleaseWithoutUpstreamOrGh(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, want string
		upstream   bool
		ghErr      error
		calls      int
	}{
		{"no upstream", "release에는 upstream이 필요하다: git push -u <remote> <branch>", false, nil, 0},
		{"gh missing", "gh auth login", true, errors.New("gh executable not found"), 1},
		{"gh failed", "gh auth login", true, errors.New("exit status 1"), 1},
		{"authenticated", "theora login", true, nil, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := releaseProject(t, test.upstream)
			calls := 0
			check := func(ctx context.Context, project string) error {
				calls++
				if ctx == nil || project != dir {
					t.Fatalf("check args: %v, %s", ctx, project)
				}
				return test.ghErr
			}
			var out, stderr bytes.Buffer
			code := execute(context.Background(), []string{"run", "--child"}, dir, &out, &stderr, "127.0.0.1:0", check)
			wantCode := 2
			if test.name == "authenticated" {
				wantCode = 1 // Release checks passed; provider login is still required.
			}
			if code != wantCode || !strings.Contains(stderr.String(), test.want) || calls != test.calls {
				t.Fatalf("exit=%d calls=%d stderr=%s", code, calls, &stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
				t.Fatalf("startup left run lock: %v", err)
			}
		})
	}
}

func TestRunReleaseDisabledSkipsChecks(t *testing.T) {
	t.Parallel()
	dir := gitProject(t) // No upstream and no release branch.
	var out, stderr bytes.Buffer
	check := func(context.Context, string) error {
		t.Fatal("gh must not run when release is disabled")
		return nil
	}
	code := execute(context.Background(), []string{"run", "--child"}, dir, &out, &stderr, "127.0.0.1:0", check)
	if code != 1 || !strings.Contains(stderr.String(), "theora login") {
		t.Fatalf("exit=%d stderr=%s", code, &stderr)
	}
}

func TestOtherCommandsSkipReleaseChecks(t *testing.T) {
	t.Parallel()
	dir := releaseProject(t, false)
	check := func(context.Context, string) error {
		t.Fatal("non-run command must not check gh")
		return nil
	}
	for _, command := range []string{"status", "usage", "gate"} {
		t.Run(command, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // Stop gate without running its commands.
			var out, stderr bytes.Buffer
			code := execute(ctx, []string{command}, dir, &out, &stderr, "127.0.0.1:0", check)
			if code == 2 || strings.Contains(stderr.String(), "releaseには") || strings.Contains(stderr.String(), "gh auth login") {
				t.Fatalf("%s checked release: exit=%d stderr=%s", command, code, &stderr)
			}
		})
	}
}
