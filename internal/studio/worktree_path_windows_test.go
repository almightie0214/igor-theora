//go:build windows

package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeWindowsUnsupportedPathHasNoAllocationEffects(t *testing.T) {
	c, port := worktreeFixture(t)
	c.Root = filepath.Join(c.Root, strings.Repeat("long", 40), strings.Repeat("root", 40))
	if err := os.MkdirAll(c.Root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := AllocateWorktree(context.Background(), c, port); err == nil || !strings.Contains(err.Error(), "Windows GIT_DIR limit") {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(c.Root)
	if err != nil || len(entries) != 0 {
		t.Fatal("intent created before preflight", entries, err)
	}
	if refs := strings.TrimSpace(worktreeGit(t, c.GitRepository, "for-each-ref", "--format=%(refname)", "refs/heads/studio/")); refs != "" {
		t.Fatal("branch created", refs)
	}
}

func TestWorktreeWindowsPathBudgetCountsUTF8(t *testing.T) {
	r := WorktreeReceipt{GitRepository: `C:\repo`, Path: filepath.Join(`C:\repo`, strings.Repeat("가", 72))}
	if _, err := worktreeAddPath(r); err == nil {
		t.Fatal("UTF-8 byte limit ignored")
	}
	r.Path = filepath.Join(`C:\repo`, strings.Repeat("a", 215))
	if _, err := worktreeAddPath(r); err != nil {
		t.Fatal("220-byte boundary refused", err)
	}
}
