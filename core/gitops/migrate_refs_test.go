package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateNumericRefs(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	wtOld := filepath.Join(dir, ".theora", "worktrees", "alpha--step-a--a1")
	seedOldRefsForTest(t, ctx, r, dir, wtOld, base)
	mapGoal, mapTask := testRefMappers()

	mig, err := r.MigrateNumericRefs(ctx, mapGoal, mapTask, []int64{41})
	if err != nil {
		t.Fatalf("MigrateNumericRefs: %v", err)
	}
	verifyMigratedWorktree(t, ctx, r, dir, wtOld)
	verifyMigratedBranchesAndCompare(t, ctx, r, base)
	verifyWikiRefAbsent(t, ctx, r, "refs/theora-wiki/41")

	// Idempotent second call leaves migrated refs intact.
	if _, err := r.MigrateNumericRefs(ctx, mapGoal, mapTask, []int64{41}); err != nil {
		t.Fatalf("second MigrateNumericRefs: %v", err)
	}

	// Rollback restores worktree, branches, compare ref, and dropped wiki ref.
	if err := mig.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	verifyOriginalsRestored(t, ctx, r, dir, wtOld, base)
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
	_, err := r.MigrateNumericRefs(ctx,
		func(g string) (string, bool) { return "G-4", g == "alpha" },
		func(g, k string) (string, bool) { return "T-4", g == "alpha" && k == "step-a" },
		nil,
	)
	if err == nil {
		t.Fatal("expected conflict error when target branch exists")
	}
	if ok, err := r.BranchExists(ctx, "theora/alpha/step-a/a1"); err != nil || !ok {
		t.Fatalf("original branch lost after conflict: ok=%v err=%v", ok, err)
	}
}

func TestMigrateNumericRefsConcurrentCompareRef(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	wtOld := filepath.Join(dir, ".theora", "worktrees", "alpha--step-a--a1")
	seedOldRefsForTest(t, ctx, r, dir, wtOld, base)
	otherCommit := commitSecondChange(t, ctx, r, dir)
	mapGoal, mapTask := testRefMappers()

	// Simulate another Git session creating refs/theora-compare/G-7/T-9 after planning finishes.
	_, err := r.migrateNumericRefs(ctx, mapGoal, mapTask, []int64{41}, migrateHooks{
		beforeApply: func() error {
			_, err := r.run(ctx, dir, nil, nil, "update-ref", "--no-deref", "refs/theora-compare/G-7/T-9", otherCommit)
			return err
		},
	})
	if err == nil {
		t.Fatal("expected atomic ref transaction failure when target compare ref appeared concurrently")
	}
	// Both the concurrently created target ref and every original ref/worktree must be preserved.
	if got, err := r.CompareRef(ctx, "G-7", "T-9", ""); err != nil || got != otherCommit {
		t.Fatalf("concurrent target compare ref overwritten: got=%q err=%v want=%q", got, err, otherCommit)
	}
	refs, err := r.listRefOIDs(ctx, "refs/theora-compare/")
	if err != nil || refs["refs/theora-compare/theora-compare-ab/arm-a"] != base {
		t.Fatalf("source compare ref lost after concurrent failure: %+v %v", refs, err)
	}
	verifyOriginalsRestored(t, ctx, r, dir, wtOld, base)
}

func TestMigrateNumericRefsWriteOwnerFailureRollback(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()

	wtOld := filepath.Join(dir, ".theora", "worktrees", "alpha--step-a--a1")
	wtNew := filepath.Join(dir, ".theora", "worktrees", "G-4--T-4--a1")
	seedOldRefsForTest(t, ctx, r, dir, wtOld, base)
	mapGoal, mapTask := testRefMappers()

	// Simulate an owner write failing mid-write after leaving a partial/empty .owner file on disk.
	_, err := r.migrateNumericRefs(ctx, mapGoal, mapTask, []int64{41}, migrateHooks{
		writeOwner: func(path, _ string) error {
			if wErr := os.WriteFile(path+".owner", []byte("partial"), 0600); wErr != nil {
				return wErr
			}
			return errors.New("simulated ENOSPC writing owner")
		},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated ENOSPC writing owner") {
		t.Fatalf("expected owner write failure, got %v", err)
	}
	if _, err := os.Lstat(wtNew + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("partial target .owner was not cleaned up on rollback: %v", err)
	}
	verifyOriginalsRestored(t, ctx, r, dir, wtOld, base)

	// A clean retry immediately afterward must succeed without hitting any leftover .owner conflict.
	if _, err := r.MigrateNumericRefs(ctx, mapGoal, mapTask, []int64{41}); err != nil {
		t.Fatalf("retry MigrateNumericRefs after owner write failure: %v", err)
	}
	verifyMigratedWorktree(t, ctx, r, dir, wtOld)
}

func testRefMappers() (func(string) (string, bool), func(string, string) (string, bool)) {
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
	return func(g string) (string, bool) { v, ok := goals[g]; return v, ok },
		func(g, k string) (string, bool) { v, ok := tasks[[2]string{g, k}]; return v, ok }
}

func commitSecondChange(t *testing.T, ctx context.Context, r *Repo, dir string) string {
	t.Helper()
	put(t, dir, "concurrent.txt", "other\n")
	if _, err := r.run(ctx, dir, nil, nil, "add", "concurrent.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, dir, nil, nil, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "concurrent"); err != nil {
		t.Fatal(err)
	}
	head, err := r.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return head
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
	if _, err := r.run(ctx, dir, nil, nil, "update-ref", "--no-deref", "refs/theora-wiki/41", base); err != nil {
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

func verifyWikiRefAbsent(t *testing.T, ctx context.Context, r *Repo, ref string) {
	t.Helper()
	out, err := r.run(ctx, r.path, nil, nil, "for-each-ref", ref)
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("wiki ref %s still present: %q, %v", ref, string(out), err)
	}
}

func verifyOriginalsRestored(t *testing.T, ctx context.Context, r *Repo, dir, wtOld, base string) {
	t.Helper()
	wtNew := filepath.Join(dir, ".theora", "worktrees", "G-4--T-4--a1")
	if _, err := os.Stat(wtNew); !os.IsNotExist(err) {
		t.Fatalf("migrated worktree not rolled back: %v", err)
	}
	reg, owner, err := r.Registration(ctx, wtOld)
	if err != nil || reg != "theora/alpha/step-a/a1" || owner != "theora/alpha/step-a/a1" {
		t.Fatalf("restored worktree registration = (%q, %q, %v)", reg, owner, err)
	}
	if ok, err := r.BranchExists(ctx, "theora/beta/goal-review/a2"); err != nil || !ok {
		t.Fatalf("restored standalone branch missing: ok=%v err=%v", ok, err)
	}
	wikis, err := r.listRefOIDs(ctx, "refs/theora-wiki/")
	if err != nil || wikis["refs/theora-wiki/41"] != base {
		t.Fatalf("restored wiki ref = %+v, %v; want %q", wikis, err, base)
	}
}
