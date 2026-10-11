package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type issueHost struct {
	*testHosting
	muIssue         sync.Mutex
	edits, comments []string
	fail            string
}

func (h *issueHost) sendIssue(name, path string) ([]gitops.CommandResult, error) {
	h.muIssue.Lock()
	defer h.muIssue.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if name == "edit" {
		h.edits = append(h.edits, string(data))
	} else {
		h.comments = append(h.comments, string(data))
	}
	if h.fail == name {
		return []gitops.CommandResult{{ExitCode: 5, Stderr: "secret diagnostic"}}, errors.New("secret diagnostic")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}
func (h *issueHost) EditIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 9 {
		return nil, errors.New("wrong issue")
	}
	return h.sendIssue("edit", path)
}
func (h *issueHost) CommentIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 9 {
		return nil, errors.New("wrong issue")
	}
	return h.sendIssue("comment", path)
}
func setIssueHost(f *fixture) *issueHost {
	h := &issueHost{testHosting: &testHosting{f: f}}
	f.e.deps.Hosting = h
	return h
}

func TestE2EMergeUpdatesIssueChecklist(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	h := setIssueHost(f)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Current title","summary":"Current summary","spec":"Current spec","design":"Current design","tasks":[{"id":"t1","title":"Task one","spec":"Implement t1","touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()
	extra := graph.Task{GoalID: "g1", ID: "fix-1", Title: "Added fix", Spec: "fix", Touches: []string{"fix.txt"}}
	if err := f.db.AddTask(f.ctx, "g1", extra); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	if len(h.edits) != 1 {
		t.Fatal(h.edits)
	}
	requireText(t, h.edits[0], "This is a backup copy;", "Current title", "Current summary", "Current spec", "Current design", "- [x] t1: Task one", "- [ ] fix-1: Added fix")
	if len(h.comments) != 1 {
		t.Fatal(h.comments)
	}
	requireText(t, h.comments[0], "## Task merged: g1/t1", f.task("t1").MergedCommit, "Verdict: pass")
	f.waitJobs()
}

func TestE2EParallelMergesKeepChecklist(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	h := setIssueHost(f)
	entered := make(chan struct{}, 2)
	allow := make(chan struct{})
	for _, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			entered <- struct{}{}
			select {
			case <-allow:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return writeSubmit(id+".txt", id+" implemented\n"), nil
		})
	}
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, entered)
	if f.task("t1").Status != graph.Running || f.task("t2").Status != graph.Running {
		t.Fatal("not parallel")
	}
	close(allow)
	f.waitJobs()
	f.done()
	if len(h.edits) != 2 || len(h.comments) != 2 {
		t.Fatal(h.edits, h.comments)
	}
	requireText(t, h.edits[1], "- [x] t1: t1", "- [x] t2: t2")
}

func TestE2EGoalWithoutIssueWaits(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, []graph.Task{{ID: "t0", Touches: []string{"t0.txt"}}, {ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t0", To: "t2"}}, 0)
	f.transition("t0", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t0", graph.Event{Kind: graph.AttemptStarted})
	f.transition("t0", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	h := setIssueHost(f)
	id := "theora-test"
	task := graph.Task{GoalID: id, ID: "reserved", Title: "Reserved", Spec: "spec", Status: graph.Pending, Touches: []string{"reserved.txt"}}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: "Reserved", Spec: "spec"}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	f.provider.set("reserved/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("reserved.txt", "reserved\n"), nil
	})
	f.until(func() bool {
		got, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: id, ID: task.ID})
		return err == nil && got.Status == graph.Done
	})
	if f.task("t1").Status != graph.ReadyStatus || f.task("t2").Status != graph.Pending || f.task("t1").Attempt != 0 || len(f.runs("t1")) != 0 {
		t.Fatal(f.task("t1"), f.task("t2"), f.runs("t1"))
	}
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal("started without issue")
	}
	calls, _ := h.snapshot()
	if len(h.edits)+len(h.comments) != 0 || strings.Contains(calls, "issue") {
		t.Fatal("issued issue calls while waiting or merging a reserved Goal", calls, h.edits, h.comments)
	}
	if _, err := f.db.SetGoalIssueIfMissing(f.ctx, "g1", 9); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.task("t1").Attempt != 1 {
		t.Fatal(f.task("t1"))
	}
}

func TestE2EMergeCommentsTaskReviews(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	h := setIssueHost(f)
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "Correct behavior", "tests_run": []string{"fixture gate"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Tested correction"}}})), nil
	})
	f.done()
	if len(h.comments) != 1 {
		t.Fatal(h.comments)
	}
	requireText(t, h.comments[0], "## Task merged: g1/t1", f.task("t1").MergedCommit, "Attempt 1, round 1", "Verdict: changes_requested", "Check behavior", "Needs evidence", "Attempt 1, round 2", "Verdict: pass")
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if len(h.comments) != 1 || len(h.edits) != 1 {
		t.Fatal("retried merge publication", h.comments, h.edits)
	}
}

func TestE2EIssueFailureDoesNotBlockMerge(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"edit", "comment"} {
		t.Run(op, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			h := setIssueHost(f)
			h.fail = op
			f.done()
			task := f.task("t1")
			if task.MergedCommit == "" || task.Status != graph.Done || f.gitCmd("rev-parse", "goal/g1") != task.MergedCommit {
				t.Fatal(task)
			}
			requireText(t, f.log.String(), `"level":"WARN"`, `"goal":"g1"`, `"event":"merge_`+op+`"`, `"exit":5`)
			if strings.Contains(f.log.String(), "secret diagnostic") {
				t.Fatal(f.log.String())
			}
			for i := 0; i < 3; i++ {
				f.tick()
			}
			if len(h.edits) != 1 || len(h.comments) != 1 {
				t.Fatal(h.edits, h.comments)
			}
		})
	}
}
