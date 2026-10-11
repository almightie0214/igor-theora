package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func repoGoalDesign(f *fixture, body string) (string, string) {
	f.write("docs/design/g1.md", body)
	f.gitCmd("add", "docs/design/g1.md")
	f.gitCmd("commit", "-m", "Design g1")
	f.gitCmd("push", "fixture", "main")
	return f.gitCmd("rev-parse", "main"), f.gitCmd("rev-parse", "main:docs/design/g1.md")
}

func TestGoalWithoutDesignKeepsRepoFile(t *testing.T) {
	// Sequential: Update and landing must retain the repository design from the same Goal's prepare.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	base, blob := repoGoalDesign(f, "# Existing repository design\n\nKeep these bytes.\n")
	f.until(func() bool { return len(runsAt(f.runs("t1"), "prepare")) > 0 && f.gitOK("rev-parse", "goal/g1") })
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob {
		t.Fatal("prepare changed the repository design")
	}
	f.tick()
	prepareRelease(f)
	// A non-design Goal update must not be mistaken for a design removal.
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	task := f.task("t1")
	data, err := json.Marshal(map[string]any{"id": goal.ID, "title": "Updated title", "spec": goal.Spec,
		"tasks": []any{map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	reopenLand(t, f)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob {
		t.Fatal("a later tick changed the repository design")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	goal, err = f.db.Goal(f.ctx, "g1")
	if err != nil || run.Status != "succeeded" || goal.LandedCommit == "" || goal.Design != "" {
		t.Fatal("Goal without design did not land", run, goal, err)
	}
	for _, ref := range []string{"main", goal.LandedCommit} {
		if f.gitCmd("rev-parse", ref+":docs/design/g1.md") != blob {
			t.Fatal("landing changed the repository design", ref)
		}
	}
	if f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("landing changed the remote repository design")
	}
	if strings.Contains(f.gitCmd("log", "--format=%s", base+".."+goal.LandedCommit), "Design ") {
		t.Fatal("Goal without design created a Design commit")
	}
}

func TestGoalWithoutDesignDoesNotNeedUpstreamAfterPrepare(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	base, blob := repoGoalDesign(f, "# Repository design\n")
	f.until(func() bool { return len(runsAt(f.runs("t1"), "prepare")) > 0 && f.gitOK("rev-parse", "goal/g1") })
	f.gitCmd("branch", "--unset-upstream", "main")
	f.tick()
	f.done()
	reopenLand(t, f)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob || f.gitCmd("rev-parse", "main") != base {
		t.Fatal("missing publication upstream changed the repository design or checkout")
	}
	if strings.Contains(f.gitCmd("log", "--format=%s", base+"..goal/g1"), "Design ") {
		t.Fatal("Goal without design created a Design commit")
	}
}

func TestGoalClearedBeforePrepareKeepsRepoFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	base, blob := repoGoalDesign(f, "# Repository design\n")
	// The branch point must come from fetched main, not the older local checkout.
	f.gitCmd("reset", "--hard", f.base)
	updateDesign(t, f, "# Registered design\n")
	updateDesign(t, f, "")
	if len(f.runs("t1")) != 0 {
		t.Fatal("test must clear before the first run")
	}
	prepareRelease(f)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob {
		t.Fatal("pre-prepare clearing changed the repository file")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || f.gitCmd("rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("pre-prepare clearing did not land the unchanged file", run)
	}
	if f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("pre-prepare clearing changed the remote file")
	}
	if strings.Contains(f.gitCmd("log", "--format=%s", base+"..main"), "Design ") {
		t.Fatal("pre-prepare clearing created a Design commit")
	}
}

func TestGoalClearAfterBranchRestoresRepoFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, blob := repoGoalDesign(f, "# Branch-point design\r\n")
	updateDesign(t, f, "# Goal design\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	updateDesign(t, f, "")
	reopenLand(t, f)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob || f.gitCmd("rev-parse", "goal/g1^") != head {
		t.Fatal("clearing did not restore the branch-point file in a new commit")
	}
	if f.gitCmd("log", "-1", "--format=%s", "goal/g1") != "Design g1" {
		t.Fatal("restoration did not use the design commit subject")
	}
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1^") != head {
		t.Fatal("unchanged restoration added another commit")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || f.gitCmd("rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("restored repository design did not land", run)
	}
	if f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("restored design was not pushed")
	}
}

func TestGoalClearAfterBranchDeletesNewFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "# New Goal design\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	updateDesign(t, f, "")
	f.tick()
	if f.gitOK("cat-file", "-e", "goal/g1:docs/design/g1.md") || f.gitCmd("rev-parse", "goal/g1^") != head {
		t.Fatal("clearing did not delete the file introduced by the Goal")
	}
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1^") != head {
		t.Fatal("unchanged deletion added another commit")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || f.gitOK("cat-file", "-e", "main:docs/design/g1.md") {
		t.Fatal("design deletion did not land", run)
	}
	if f.gitOK("--git-dir="+f.fixtureRemote, "cat-file", "-e", "main:docs/design/g1.md") {
		t.Fatal("design deletion was not pushed")
	}
}

func TestGoalClearWithoutDesignCommitKeepsRepoFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	const body = "# Registered design\n"
	_, blob := repoGoalDesign(f, body)
	updateDesign(t, f, body)
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	// No initial Design commit is needed when the registered bytes already match.
	updateDesign(t, f, "")
	reopenLand(t, f)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1:docs/design/g1.md") != blob || f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("clearing without a Design commit changed the repository file")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || f.gitCmd("rev-parse", "main:docs/design/g1.md") != blob {
		t.Fatal("repository design did not land unchanged", run)
	}
}
