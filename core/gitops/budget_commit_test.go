package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitBudget(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path, err := r.PrepareGoalDesign(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("{\"core_lines\":110}\n")
	message := "Budget g1/t1\n\nBudget-Grant: core_lines 100→110"
	id, err := r.CommitBudget(ctx, path, data, message)
	if err != nil {
		t.Fatal(err)
	}
	if gitTest(t, path, "show", "-s", "--format=%P", id) != base || gitTest(t, path, "diff", "--name-only", base, id) != "theora.budget.json" {
		t.Fatal("not a budget-only commit")
	}
	if got := gitTest(t, path, "show", "-s", "--format=%B", id); got != message {
		t.Fatal(got)
	}
	if got, err := r.FileAt(ctx, id, "theora.budget.json"); err != nil || string(got) != string(data) {
		t.Fatal(string(got), err)
	}
	if gitTest(t, dir, "rev-parse", "main") != base {
		t.Fatal("mutated main before push")
	}
	if _, err := r.CommitBudget(ctx, dir, data, message); err == nil {
		t.Fatal("accepted primary checkout")
	}
}

func TestCommitBudgetRejectsLinks(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path, err := r.PrepareGoalDesign(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	data, message := []byte("{}\n"), "Budget g1/t1"
	// Tracked links are rejected even when core.symlinks=false materializes one.
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "config", "core.symlinks", "false")
	oid, err := r.run(ctx, path, strings.NewReader(outside), nil, "hash-object", "-w", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, path, "update-index", "--add", "--cacheinfo", "120000", strings.TrimSpace(string(oid)), "theora.budget.json")
	gitTest(t, path, "commit", "-m", "link budget")
	linked := gitTest(t, path, "rev-parse", "HEAD")
	if _, err := r.CommitBudget(ctx, path, data, message); err == nil {
		t.Fatal("accepted tracked link")
	}
	if body, err := os.ReadFile(outside); err != nil || string(body) != "unchanged" {
		t.Fatal("external target changed", string(body), err)
	}
	if gitTest(t, path, "rev-parse", "HEAD") != linked {
		t.Fatal("rejection committed")
	}
}
