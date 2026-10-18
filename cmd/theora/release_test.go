package main

import (
	"bytes"
	"context"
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
			if code == 2 || strings.Contains(stderr.String(), "gh auth login") {
				t.Fatalf("%s checked release: exit=%d stderr=%s", command, code, &stderr)
			}
		})
	}
}
