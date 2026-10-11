package release

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func designRepo(t *testing.T, present bool) (*gitops.Repo, string, string) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.test"}} {
		designGit(t, dir, args...)
	}
	changeDesignRepo(t, dir, "Repository design\n", present, "Design g")
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return repo, head, dir
}

func changeDesignRepo(t *testing.T, dir, body string, present bool, subject string) {
	name := filepath.Join(dir, "docs", "design", "g.md")
	if present {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	} else if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	designGit(t, dir, "add", "-A")
	designGit(t, dir, "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", subject)
}

func designGit(t *testing.T, dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestDesignInputDistinguishesOmittedAndCleared(t *testing.T) {
	t.Parallel()
	repo, absent, dir := designRepo(t, false)
	changeDesignRepo(t, dir, "Repository design\n", true, "Design g")
	present, err := repo.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, design, candidate, subject       string
		baseFound, found, managed, interrupted bool
	}{
		{name: "omitted", candidate: "Repository design\n", baseFound: true, found: true},
		{name: "other Goal", candidate: "Task-owned design\n", subject: "Design g-other", baseFound: true, found: true},
		{name: "matching", design: "Repository design\n", candidate: "Repository design\n", baseFound: true, found: true},
		{name: "changed", design: "New design\n", candidate: "Repository design\n", baseFound: true, found: true, interrupted: true},
		{name: "clear stale", candidate: "Goal design\n", baseFound: true, found: true, managed: true, interrupted: true},
		{name: "clear restored", candidate: "Repository design\n", baseFound: true, found: true, managed: true},
		{name: "clear deleted", managed: true},
		{name: "clear empty not deleted", found: true, managed: true, interrupted: true},
		{name: "clear absent not restored", baseFound: true, managed: true, interrupted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			main := absent
			if tc.baseFound {
				main = present
			}
			// Cases share object storage but start from independent branch histories.
			designGit(t, dir, "checkout", "-b", "case/"+strings.ReplaceAll(tc.name, " ", "-"), main)
			checkDesignInput(t, repo, main, dir, tc.design, tc.candidate, tc.subject, tc.found, tc.managed, tc.interrupted)
		})
	}
}

func checkDesignInput(t *testing.T, repo *gitops.Repo, main, dir, design, candidate, subject string, found, managed, interrupted bool) {
	if managed {
		changeDesignRepo(t, dir, "Goal design\n", true, "Design g")
	}
	if subject == "" {
		subject = "Task change"
	}
	changeDesignRepo(t, dir, candidate, found, subject)
	head := strings.TrimSpace(designGit(t, dir, "rev-parse", "HEAD"))
	rn := Runner{Git: repo}
	r := Run{Task: graph.Task{GoalID: "g", ID: "later-fix"}, Candidate: head, Result: &Result{Main: main, Design: "snapshot"}}
	err := rn.designInput(context.Background(), &r, design)
	if interrupted {
		var runErr *agent.RunError
		if !errors.As(err, &runErr) || runErr.Failure != string(graph.Interrupted) || r.Result.Design != "snapshot" {
			t.Fatal("stale registered design accepted", err, r.Result)
		}
	} else if err != nil || r.Result.Design != design {
		t.Fatal("repository design rejected or card snapshot changed", err, r.Result)
	}
}

func TestDesignInputFailsOnHistoryReadError(t *testing.T) {
	t.Parallel()
	repo, head, _ := designRepo(t, true)
	rn := Runner{Git: repo}
	r := Run{Task: graph.Task{GoalID: "g"}, Candidate: head, Result: &Result{Main: "bad"}}
	if err := rn.designInput(context.Background(), &r, ""); err == nil {
		t.Fatal("unreadable design history allowed landing")
	}
}
