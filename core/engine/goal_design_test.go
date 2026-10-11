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

func TestGoalClearsDesignMatchingRepoFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	const body = "# Registered design\n"
	repoGoalDesign(f, body)
	updateDesign(t, f, body)
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	// No initial Design commit is needed when the registered bytes already match.
	updateDesign(t, f, "")
	reopenLand(t, f)
	f.tick()
	if f.gitCmd("show", "goal/g1:docs/design/g1.md") != "" || f.gitCmd("rev-parse", "goal/g1^") != head {
		t.Fatal("explicit design removal did not clear the repository file")
	}
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || f.gitCmd("show", "main:docs/design/g1.md") != "" {
		t.Fatal("explicit design removal did not land", run)
	}
}
