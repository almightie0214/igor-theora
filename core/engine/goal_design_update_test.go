package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func updateDesign(t *testing.T, f *fixture, body string) {
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	task := f.task("t1")
	data, err := json.Marshal(map[string]any{"id": goal.ID, "title": goal.Title, "spec": goal.Spec, "design": body,
		"tasks": []any{map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
}

func TestE2EGoalUpdateCommitsDesignOnExistingBranch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Design A\n")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Design: docs/design/g1.md")
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Design: docs/design/g1.md")
		return passReview(), nil
	})
	prepareRelease(f)
	before := f.gitCmd("rev-parse", "goal/g1")
	updateDesign(t, f, "Design B\n")
	// The DB update may outlive its process before Git is changed.
	reopenLand(t, f)
	f.tick()
	head := f.gitCmd("rev-parse", "goal/g1")
	if head == before || f.gitCmd("rev-parse", head+"^") != before || f.gitCmd("show", head+":docs/design/g1.md") != "Design B" {
		t.Fatal("design update was not a separate commit on the existing Goal")
	}
	if f.gitCmd("log", "-1", "--format=%s", head) != "Design g1" || f.gitCmd("diff-tree", "--no-commit-id", "--name-only", "-r", head) != "docs/design/g1.md" {
		t.Fatal("design update included unrelated changes")
	}
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("unchanged design added another commit")
	}
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Design: docs/design/g1.md", "Design B")
		return passReview(), nil
	})
	enableRelease(f)
	waitRelease(f, 1)
	if f.gitCmd("show", "main:docs/design/g1.md") != "Design B" {
		t.Fatal("updated design did not land")
	}
}

type cancelledDesignGit struct {
	Git
	cancel context.CancelFunc
	cause  error
}

func (g cancelledDesignGit) FileAt(context.Context, string, string) ([]byte, error) {
	g.cancel()
	return nil, g.cause
}

func TestGoalDesignReadCancellationRetainsShutdownCause(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.e = New(f.deps)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	cause := errors.New("read file at commit: git show: exit status 128")
	f.e.deps.Git = cancelledDesignGit{Git: f.git, cancel: cancel, cause: cause}
	err := f.e.Tick(ctx)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, cause) {
		t.Fatal("cancelled design read lost shutdown or command cause", err)
	}
}

type deniedDesignGit struct{ Git }

func (g deniedDesignGit) CasBranch(context.Context, string, string, string) error {
	return errors.New("design CAS denied")
}

func TestGoalDesignUpdateFailureLeavesBranchAndRetries(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Design A\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	updateDesign(t, f, "Design B\n")
	f.e.deps.Git = deniedDesignGit{f.git}
	if err := f.e.Tick(f.ctx); err == nil || !strings.Contains(err.Error(), "design CAS denied") {
		t.Fatal("design failure was hidden", err)
	}
	if f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("failed design update changed branch")
	}
	f.e.deps.Git = f.git
	// An open merge must not make the tick wait or start landing stale design.
	f.e.mergeMu.Lock()
	busyErr := f.e.Tick(f.ctx)
	f.e.mergeMu.Unlock()
	if busyErr != nil || f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("busy merge did not leave design pending", busyErr)
	}
	f.tick()
	if f.gitCmd("show", "goal/g1:docs/design/g1.md") != "Design B" {
		t.Fatal("design retry lost the DB update")
	}
	updateDesign(t, f, "")
	f.tick()
	if f.gitOK("cat-file", "-e", "goal/g1:docs/design/g1.md") {
		t.Fatal("cleared design remained on the Goal branch")
	}
}

func (g cancelledDesignGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }

func (g deniedDesignGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
