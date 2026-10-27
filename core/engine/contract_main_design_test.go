package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"strings"
	"testing"
)

func TestGoalDesignPublication(t *testing.T) {
	t.Parallel()
	checkInputs(t, []contractInput{
		{"DesignDirectWithPulls", caseDesignDirectWithPulls},
		{"DesignTaskEditsRemainOnMain", caseDesignTaskEditsRemainOnMain},
		{"DesignPublishFailureIsPerGoal", caseDesignPublishFailureIsPerGoal},
		{"DesignAdmission", caseDesignAdmission},
	})
}

func caseDesignDirectWithPulls(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, host, _ := attachPullFixture(f)
	queries := 0
	host.onList = func(string) { queries++ }
	entered, _ := holdControlTask(f, "t1")
	updateDesign(t, f, "Card design\n")
	f.tick()
	if queries != 0 || host.created != 0 || len(host.autos) != 0 || host.disabled != 0 {
		t.Fatal("설계 발행이 PR을 호출함", queries, host)
	}
	head := f.publishedHead()
	if len(f.calls("PushCommit")) != 1 || f.fileAt(head, "docs/design/g1.md") != "Card design\n" || designCard(t, f).DesignPublished == "" {
		t.Fatal("설계를 main에 직접 push하지 않음", f.calls("PushCommit"), designCard(t, f))
	}
	awaitSignal(t, f.waitCtx, entered)
	assertStartedDesign(t, f, "t1", "Card design\n")
}

func caseDesignTaskEditsRemainOnMain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Card design\n")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("docs/design/g1.md", "Task edited design\n"), nil
	})
	f.done()
	head := f.task("t1").MergedCommit
	f.tick()
	if f.remoteHead() != head || strings.TrimSpace(f.fileAt(f.remoteHead(), "docs/design/g1.md")) != "Task edited design" {
		t.Fatal("Task edit reset")
	}
}

func caseDesignPublishFailureIsPerGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Unpublished design\n")
	goal := graph.Goal{ID: "g2", Title: "Other", Spec: "Other", Issue: 9}
	task := graph.Task{GoalID: "g2", ID: "t2", Title: "Other", Spec: "Other", Status: graph.Pending, Touches: []string{"t2.txt"}}
	if err := f.db.AddGoal(f.ctx, goal, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if f.commitSubject(commit) == "Design g1" {
			return errors.New("design denied")
		}
		return f.git.PushCommit(ctx, remote, commit, branch)
	}}
	f.until(func() bool { return goalTask(t, f, "g2", "t2").Status == graph.Done })
	if f.provider.count("t1/implementer") != 0 || f.task("t1").Status == graph.Running || !strings.Contains(f.log.String(), "design publication failed") {
		t.Fatal(f.task("t1"), f.log.String())
	}
	updateDesign(t, f, "")
	f.done()
	if _, err := f.git.FileAt(f.ctx, f.remoteHead(), "docs/design/g1.md"); !errors.Is(err, gitops.ErrFileNotFound) {
		t.Fatal("empty card wrote a file")
	}
}
