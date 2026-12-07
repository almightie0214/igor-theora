package taskloop_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func testShell(ctx context.Context, line string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", line)
}

func linkDirectory(t *testing.T, repo, outside string) {
	t.Helper()
	if err := os.Symlink(outside, filepath.Join(repo, "linked")); err != nil {
		t.Fatal(err)
	}
}

func checkSRTWorkspace(t *testing.T, progress, home string) {
	t.Helper()
	checkWorkspaceRemoved(t, progress, home)
}

func checkPrivateHome(t *testing.T, home string) {
	t.Helper()
	for _, name := range []string{"config", "data", "projects"} {
		dir := filepath.Join(home, name)
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0700 {
			t.Errorf("%s mode %v, want 0700", dir, info.Mode())
		}
	}
}
