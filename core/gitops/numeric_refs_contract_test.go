package gitops

import (
	"context"
	"path/filepath"
	"testing"
)

func TestGitopsNumericRefs(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	t.Run("TaskBranches", func(t *testing.T) {
		checkInvalidTaskBranches(t, ctx, r, dir, base)
		path := filepath.Join(dir, ".theora", "worktrees", "G-1--T-1--a1")
		if err := r.AddWorktree(ctx, path, "theora/G-1/T-1/a1", base); err != nil {
			t.Fatalf("AddWorktree numeric branch: %v", err)
		}
		if err := r.RemoveWorktree(ctx, path, "theora/G-1/T-1/a1"); err != nil {
			t.Fatalf("RemoveWorktree numeric branch: %v", err)
		}
	})

	t.Run("CompareRefsAndCarry", func(t *testing.T) {
		path := filepath.Join(dir, ".theora", "worktrees", "G-1--T-2--a1")
		if err := r.AddWorktree(ctx, path, "theora/G-1/T-2/a1", base); err != nil {
			t.Fatalf("AddWorktree numeric branch: %v", err)
		}
		put(t, path, "file", "numeric candidate\n")
		candidate := capture(t, r, path, 1)
		checkInvalidCompareRefs(t, ctx, r, candidate)
		if got, err := r.CompareRef(ctx, "G-1", "T-2", candidate); err != nil || got != candidate {
			t.Fatalf("CompareRef numeric write: got=%q err=%v", got, err)
		}
		if got, err := r.CompareRef(ctx, "G-1", "T-2", ""); err != nil || got != candidate {
			t.Fatalf("CompareRef numeric read: got=%q err=%v", got, err)
		}
		if _, err := r.Carry(ctx, path, "slug", "T-2", 1); err == nil {
			t.Fatal("Carry accepted non-numeric goal ID")
		}
		if _, err := r.Carry(ctx, path, "G-1", "slug", 1); err == nil {
			t.Fatal("Carry accepted non-numeric task ID")
		}
		if err := r.RemoveWorktree(ctx, path, "theora/G-1/T-2/a1"); err != nil {
			t.Fatalf("RemoveWorktree numeric branch: %v", err)
		}
	})
}

func checkInvalidTaskBranches(t *testing.T, ctx context.Context, r *Repo, dir, base string) {
	t.Helper()
	wt := filepath.Join(dir, ".theora", "worktrees", "bad-wt")
	for _, branch := range []string{
		"theora/slug/t/a1",
		"theora/G-1/slug/a1",
		"theora/G-0/T-1/a1",
		"theora/G-1/T-0/a1",
		"theora/G-1/T-1/a0",
		"theora/G-01/T-1/a1",
		"theora/G-1/T-1/b1",
		"theora/G-1/T-1",
		"theora/G-1/T-1/a1/extra",
	} {
		if err := r.AddWorktree(ctx, wt, branch, base); err == nil {
			t.Fatalf("AddWorktree accepted non-numeric task branch %q", branch)
		}
		if err := r.RenameBranch(ctx, "theora/G-1/T-1/a1", branch); err == nil {
			t.Fatalf("RenameBranch accepted non-numeric target branch %q", branch)
		}
		if err := r.RemoveWorktree(ctx, wt, branch); err == nil {
			t.Fatalf("RemoveWorktree accepted non-numeric branch %q", branch)
		}
	}
}

func checkInvalidCompareRefs(t *testing.T, ctx context.Context, r *Repo, candidate string) {
	t.Helper()
	for _, pair := range [][2]string{
		{"goal", "task"},
		{"G-1", "task"},
		{"goal", "T-1"},
		{"G-0", "T-1"},
		{"G-1", "T-0"},
		{"G-01", "T-1"},
		{"G-1", "T-01"},
		{"theora-compare-ab", "p1-a"},
	} {
		if _, err := r.CompareRef(ctx, pair[0], pair[1], candidate); err == nil {
			t.Fatalf("CompareRef write accepted non-numeric pair %v", pair)
		}
		if _, err := r.CompareRef(ctx, pair[0], pair[1], ""); err == nil {
			t.Fatalf("CompareRef read accepted non-numeric pair %v", pair)
		}
	}
}
