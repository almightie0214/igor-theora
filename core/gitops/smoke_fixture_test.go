package gitops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setWorktreeFixtureExcludes(root, patterns string) error {
	path := filepath.Join(root, ".git", "fixture-excludes")
	if err := os.WriteFile(path, []byte(patterns), 0600); err != nil {
		return err
	}
	_, err := gitRun(root, "config", "--local", "core.excludesFile", path)
	return err
}

func TestWorktreeFilesWithoutWorktree(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp(testRootDir, "no-worktree-")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got, err := WorktreeFiles(ctx, dir); err == nil {
		t.Fatalf("directory outside Git accepted: %q", got)
	}
	gitTest(t, dir, "init", "--bare")
	if got, err := WorktreeFiles(ctx, dir); err == nil {
		t.Fatalf("bare repository accepted: %q", got)
	}
}

func TestWorktreeFilesLargeList(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	gitTest(t, root, "init", "--template=")
	if err := setWorktreeFixtureExcludes(root, ""); err != nil {
		t.Fatal(err)
	}
	suffix := strings.Repeat("x", 110) + ".txt"
	// These 4,600 paths produce more than 512 KiB of NUL-delimited output.
	want := make([]string, 4600)
	for i := range want {
		want[i] = fmt.Sprintf("%04d-%s", i, suffix)
		put(t, root, want[i], "")
	}
	got, err := WorktreeFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("listed %d files, want %d", len(got), len(want))
	}
	for i, name := range got {
		if name != want[i] {
			t.Fatalf("path %d = %q, want %q", i, name, want[i])
		}
	}
}

func put(t *testing.T, dir, name, data string) {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
