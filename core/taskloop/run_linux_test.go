package taskloop_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

// running reports whether a process carries token as an argument. Sandbox
// PIDs are local to bubblewrap's namespace, so Linux matches the token.
func running(_ []uint32, token string) (bool, error) {
	dirs, err := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, path := range dirs {
		data, _ := os.ReadFile(path) // a process may exit mid-scan
		if slices.Contains(strings.Split(string(data), "\x00"), token) {
			return true, nil
		}
	}
	return false, err
}
