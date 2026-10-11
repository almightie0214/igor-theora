package release

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func designRepo(t *testing.T, body string) (*gitops.Repo, string) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.test"}} {
		designGit(t, dir, args...)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs", "design"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "design", "g.md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	designGit(t, dir, "add", ".")
	designGit(t, dir, "-c", "commit.gpgsign=false", "commit", "-m", "Repository design")
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return repo, head
}

func designGit(t *testing.T, dir string, args ...string) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestDesignInputDistinguishesOmittedAndCleared(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		design      string
		updates     []string
		interrupted bool
	}{
		{name: "omitted"},
		{name: "matching", design: "Repository design\n"},
		{name: "changed", design: "New design\n", interrupted: true},
		{name: "cleared", updates: []string{"Repository design\n", ""}, interrupted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := newLandGateStore(t)
			repo, head := designRepo(t, "Repository design\n")
			rn.Git = repo
			ctx := context.Background()
			for _, design := range tc.updates {
				data, err := json.Marshal(map[string]any{"id": "g", "title": "g", "spec": "g", "design": design,
					"tasks": []any{map[string]string{"id": "t", "title": "t", "spec": "t"}}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := rn.Store.UpdateGoal(ctx, data, "human"); err != nil {
					t.Fatal(err)
				}
			}
			r := Run{Task: graph.Task{GoalID: "g", ID: "later-fix"}, Candidate: head, Result: &Result{Design: "snapshot"}}
			err := rn.designInput(ctx, &r, tc.design)
			if tc.interrupted {
				var runErr *agent.RunError
				if !errors.As(err, &runErr) || runErr.Failure != string(graph.Interrupted) || r.Result.Design != "snapshot" {
					t.Fatal("stale registered design accepted", err, r.Result)
				}
			} else if err != nil || r.Result.Design != tc.design {
				t.Fatal("repository design rejected or card snapshot changed", err, r.Result)
			}
		})
	}
}

func TestDesignInputFailsOnHistoryReadError(t *testing.T) {
	t.Parallel()
	rn, _ := newLandGateStore(t)
	repo, head := designRepo(t, "Repository design\n")
	rn.Git = repo
	if err := rn.Store.Close(); err != nil {
		t.Fatal(err)
	}
	r := Run{Task: graph.Task{GoalID: "g"}, Candidate: head, Result: &Result{}}
	if err := rn.designInput(context.Background(), &r, ""); err == nil {
		t.Fatal("unreadable design history allowed landing")
	}
}
