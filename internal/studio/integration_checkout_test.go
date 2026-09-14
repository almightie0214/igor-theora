package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishIntegrationRejectsLinkedCheckout(t *testing.T) {
	c := publishFixture(t, "diverged")
	checkout := candidateTempDir(t)
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "worktree", "add", checkout, strings.TrimPrefix(c.IntegrationGitTarget.BranchRef, "refs/heads/"))
	before := worktreeGit(t, checkout, "write-tree")
	files := worktreeGit(t, checkout, "diff", "HEAD")
	out, err := PublishIntegration(context.Background(), c)
	if err == nil || out.EffectState != "not_started" {
		t.Fatalf("linked checkout accepted: %+v %v", out, err)
	}
	if got := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationGitTarget.BranchRef)); got != c.Admission.Head {
		t.Fatal("rejection moved checked-out ref", got)
	}
	if before != worktreeGit(t, checkout, "write-tree") || files != worktreeGit(t, checkout, "diff", "HEAD") {
		t.Fatal("rejection changed linked checkout index or files")
	}
}

func TestPublishIntegrationCheckoutFence(t *testing.T) {
	c := publishFixture(t, "diverged")
	release, err := acquireIntegrationCheckoutFence(c)
	if err != nil {
		t.Fatal(err)
	}
	// Git attachment, another executor, and replay after a crash all fail closed
	// while the exclusive file occupies Git's registration directory path.
	checkout := candidateTempDir(t)
	cmd := newWorktreeGitCommand(context.Background(), c.IntegrationGitTarget.GitRepository, "worktree", "add", checkout, strings.TrimPrefix(c.IntegrationGitTarget.BranchRef, "refs/heads/"))
	if raw, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("checkout crossed publication fence: %s", raw)
	}
	if _, err := acquireIntegrationCheckoutFence(c); err == nil {
		t.Fatal("second publisher stole checkout fence")
	}
	if _, err := PublishIntegration(context.Background(), c); err == nil {
		t.Fatal("leftover fence authorized blind replay")
	}
	raw, err := os.ReadFile(filepath.Join(c.IntegrationGitTarget.GitRepository, "worktrees"))
	if err != nil || !strings.Contains(string(raw), c.Admission.Intent) || strings.Contains(string(raw), "MutationAllowed") {
		t.Fatalf("fence identity or authority: %s %v", raw, err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	out, err := PublishIntegration(context.Background(), c)
	if err != nil || out.Outcome != "update_acknowledged" {
		t.Fatalf("publication after own fence release: %+v %v", out, err)
	}
	if _, err := os.Lstat(filepath.Join(c.IntegrationGitTarget.GitRepository, "worktrees")); !os.IsNotExist(err) {
		t.Fatal("successful publication left checkout fence", err)
	}
}

func TestPublishIntegrationRacedCheckoutPreserved(t *testing.T) {
	c := publishFixture(t, "diverged")
	if err := validatePublishIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	checkout := candidateTempDir(t)
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "worktree", "add", checkout, strings.TrimPrefix(c.IntegrationGitTarget.BranchRef, "refs/heads/"))
	if _, err := updateIntegrationRef(context.Background(), c); err == nil {
		t.Fatal("attachment between validation and update crossed fence")
	}
	if got := strings.TrimSpace(worktreeGit(t, checkout, "rev-parse", "HEAD")); got != c.Admission.Head {
		t.Fatal("raced checkout moved", got)
	}
	if got := worktreeGit(t, checkout, "status", "--porcelain"); got != "" {
		t.Fatal("raced checkout dirtied", got)
	}
}
