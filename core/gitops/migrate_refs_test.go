package gitops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateNumericRefs(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	wtOld := filepath.Join(dir, ".theora", "worktrees", "alpha--step-a--a1")
	seedOldRefsForTest(t, ctx, r, dir, wtOld, base)

	goals := map[string]string{
		"alpha":             "G-4",
		"beta":              "G-5",
		"theora-compare-ab": "G-7",
	}
	tasks := map[[2]string]string{
		{"alpha", "step-a"}:            "T-4",
		{"beta", "goal-review"}:        "T-7",
		{"theora-compare-ab", "arm-a"}: "T-9",
	}
	mapGoal := func(g string) (string, bool) { v, ok := goals[g]; return v, ok }
	mapTask := func(g, k string) (string, bool) { v, ok := tasks[[2]string{g, k}]; return v, ok }

	if err := r.MigrateNumericRefs(ctx, mapGoal, mapTask); err != nil {
		t.Fatalf("MigrateNumericRefs: %v", err)
	}
	verifyMigratedWorktree(t, ctx, r, dir, wtOld)
	verifyMigratedBranchesAndCompare(t, ctx, r, base)

	// Idempotent second call leaves migrated refs intact.
	if err := r.MigrateNumericRefs(ctx, mapGoal, mapTask); err != nil {
		t.Fatalf("second MigrateNumericRefs: %v", err)
	}
}

func seedOldRefsForTest(t *testing.T, ctx context.Context, r *Repo, dir, wtOld, base string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(wtOld), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, dir, nil, nil, "worktree", "add", "-b", "theora/alpha/step-a/a1", wtOld, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wtOld+".owner", []byte("theora/alpha/step-a/a1"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, dir, nil, nil, "branch", "theora/beta/goal-review/a2", base); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, dir, nil, nil, "update-ref", "--no-deref", "refs/theora-compare/theora-compare-ab/arm-a", base); err != nil {
		t.Fatal(err)
	}
}

func verifyMigratedWorktree(t *testing.T, ctx context.Context, r *Repo, dir, wtOld string) {
	t.Helper()
	wtNew := filepath.Join(dir, ".theora", "worktrees", "G-4--T-4--a1")
	if _, err := os.Stat(wtOld); !os.IsNotExist(err) {
		t.Fatalf("old worktree still exists: %v", err)
	}
	if _, err := os.Stat(wtOld + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("old worktree owner still exists: %v", err)
	}
	reg, owner, err := r.Registration(ctx, wtNew)
	if err != nil || reg != "theora/G-4/T-4/a1" || owner != "theora/G-4/T-4/a1" {
		t.Fatalf("migrated worktree registration = (%q, %q, %v)", reg, owner, err)
	}
}

func verifyMigratedBranchesAndCompare(t *testing.T, ctx context.Context, r *Repo, base string) {
	t.Helper()
	if ok, err := r.BranchExists(ctx, "theora/G-5/T-7/a2"); err != nil || !ok {
		t.Fatalf("migrated standalone branch missing: ok=%v err=%v", ok, err)
	}
	if ok, err := r.BranchExists(ctx, "theora/beta/goal-review/a2"); err != nil || ok {
		t.Fatalf("old standalone branch still exists: ok=%v err=%v", ok, err)
	}
	got, err := r.CompareRef(ctx, "G-7", "T-9", "")
	if err != nil || got != base {
		t.Fatalf("migrated compare ref = (%q, %v); want %q", got, err, base)
	}
	refs, err := r.listRefOIDs(ctx, "refs/theora-compare/")
	if err != nil || len(refs) != 1 || refs["refs/theora-compare/G-7/T-9"] != base {
		t.Fatalf("unexpected compare refs after migration: %+v %v", refs, err)
	}
}

func TestMigrateNumericRefsConflictPreservesOriginals(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	if _, err := r.run(ctx, dir, nil, nil, "branch", "theora/alpha/step-a/a1", base); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, dir, nil, nil, "branch", "theora/G-4/T-4/a1", base); err != nil {
		t.Fatal(err)
	}
	err := r.MigrateNumericRefs(ctx,
		func(g string) (string, bool) { return "G-4", g == "alpha" },
		func(g, k string) (string, bool) { return "T-4", g == "alpha" && k == "step-a" },
	)
	if err == nil {
		t.Fatal("expected conflict error when target branch exists")
	}
	if ok, err := r.BranchExists(ctx, "theora/alpha/step-a/a1"); err != nil || !ok {
		t.Fatalf("original branch lost after conflict: ok=%v err=%v", ok, err)
	}
}
