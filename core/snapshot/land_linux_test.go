package snapshot_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The commit delivered to the project must preserve the executable bit.
func TestLandExecutable(t *testing.T) {
	work, base := testdir.New(t), testdir.New(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = base
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %s: %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "-qm", "base", "--allow-empty")
	if err := os.WriteFile(filepath.Join(work, "run"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	r := open(t, work, testdir.New(t))
	r.SetExportBase(base, nil)
	landed, err := r.Land(t.Context(), take(t, r), base, git("rev-parse", "HEAD"), "land")
	if err != nil {
		t.Fatal(err)
	}
	if mode := git("ls-tree", landed, "run"); !strings.HasPrefix(mode, "100755 ") {
		t.Fatalf("landed mode: %s", mode)
	}
}
