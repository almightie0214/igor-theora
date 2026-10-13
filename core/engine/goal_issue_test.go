package engine

import (
	"context"
	"errors"
	"fmt"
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
	muIssue                 sync.Mutex
	edits, comments, closes []string
	fail                    string
	cancelClose             context.CancelFunc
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
func (h *issueHost) CloseIssue(ctx context.Context, number int, text string) ([]gitops.CommandResult, error) {
	h.muIssue.Lock()
	defer h.muIssue.Unlock()
	tasks, err := h.f.db.Tasks(ctx, "g1")
	if err != nil {
		return nil, err
	}
	if number != 9 || graph.GoalStatus(tasks) != "done" {
		h.f.t.Error("closed before all Tasks done", number, tasks)
	}
	h.closes = append(h.closes, text)
	if h.cancelClose != nil {
		if ctx.Err() != nil {
			h.f.t.Error("close received a cancelled context")
		}
		h.cancelClose()
		if !errors.Is(ctx.Err(), context.Canceled) {
			h.f.t.Error("close context did not receive cancellation")
		}
		return []gitops.CommandResult{{ExitCode: -1, Stderr: "secret diagnostic"}}, ctx.Err()
	}
	if h.fail == "close" {
		return []gitops.CommandResult{{Argv: []string{"gh", "issue", "close", "9"}, ExitCode: 5, Stderr: "secret diagnostic"}}, errors.New("secret diagnostic")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}

func setIssueHost(f *fixture) *issueHost {
	h := &issueHost{testHosting: &testHosting{f: f}}
	f.e.deps.Hosting = h
	return h
}

func TestE2EMergeUpdatesIssueChecklist(t *testing.T) {
	t.Parallel()
	tasks := oneTask()
	tasks = append(tasks, graph.Task{ID: "fix-1", Title: "Added fix", Spec: "fix", Touches: []string{"fix.txt"}, Status: graph.Pending})
	f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "fix-1"}})
	h := setIssueHost(f)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Current title","summary":"Current summary","spec":"Current spec","design":"Current design","tasks":[{"id":"t1","title":"Task one","spec":"Implement t1","touches":["t1.txt"]},{"id":"fix-1","title":"Added fix","spec":"fix","touches":["fix.txt"],"deps":["t1"]},{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["fix.txt","t1.txt"],"deps":["t1","fix-1"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Limits.MaxParallelTasks = 1
	f.tick()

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
	if len(h.edits) != 3 || len(h.comments) != 3 {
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
	seedTaskMerge(f, "t0")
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
		return passReview(1), nil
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

func TestE2EIssueClosedWhenLastTaskDone(t *testing.T) {
	t.Parallel()
	for _, reviewed := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("review=%t/failure=%t", reviewed, failed), func(t *testing.T) {
				tasks := oneTask()
				if reviewed {
					tasks = twoReviewTasks()
				}
				f := newFixture(t, tasks, nil)
				h := setIssueHost(f)
				if failed {
					h.fail = "close"
				}
				f.done()
				last := "t1"
				stage := "merge"
				if reviewed {
					last = "goal-review"
					stage = "goal_review"
				}
				if len(h.closes) != 1 || h.closes[0] != "Merged into main: "+f.task(last).MergedCommit {
					t.Fatal(h.closes)
				}
				if f.task(last).Status != graph.Done {
					t.Fatal(f.task(last))
				}
				for i := 0; i < 3; i++ {
					f.tick()
				}
				if len(h.closes) != 1 {
					t.Fatal("retried close", h.closes)
				}
				assertIssueCloseNotes(t, f, last, stage, failed)
				if failed {
					requireText(t, f.log.String(), `"event":"close"`, `"exit":5`)
				}
				goal, err := f.db.Goal(f.ctx, "g1")
				if err != nil || goal.LandedCommit != "" {
					t.Fatal(goal, err)
				}
			})
		}
	}
}

func assertIssueCloseNotes(t *testing.T, f *fixture, last, stage string, failed bool) {
	if strings.Contains(f.log.String(), "secret diagnostic") {
		t.Fatal(f.log.String())
	}
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: last}, stage)
	if err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if strings.Contains(event.Payload, "secret diagnostic") {
			t.Fatal(event)
		}
		if strings.Contains(event.Payload, `"issue_close_failed":9`) {
			found = true
		}
	}
	if found != failed {
		t.Fatal("failure note", found, failed, events)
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
			if task.MergedCommit == "" || task.Status != graph.Done || f.remoteHead() != task.MergedCommit {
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
