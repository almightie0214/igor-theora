package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func caseIssueReviewFields(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecaseIssueReviewFields) }

func bubblecaseIssueReviewFields(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	h := setIssueHost(f)
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_review", agent.Review{
			Verdict: "pass", Summary: "Reviewed", Prior: []agent.PriorFinding{}, Findings: []agent.Finding{
				{Severity: "minor", File: "t1.txt", Line: 1, Summary: "All fields", Reason: "First evidence", Trigger: "First situation", Fix: "First proposal"},
				{Severity: "minor", File: "t1.txt", Line: 2, Summary: "Trigger only", Reason: "Second evidence", Trigger: "Second situation"},
				{Severity: "minor", File: "t1.txt", Line: 3, Summary: "Fix only", Reason: "Third evidence", Fix: "Third proposal"},
				{Severity: "minor", File: "t1.txt", Line: 4, Summary: "No optional fields", Reason: "Fourth evidence"},
			},
		})), nil
	})
	f.done()
	if task := f.task("t1"); task.Status != graph.Done || task.MergedCommit == "" || task.MergedCommit != f.remoteHead() {
		t.Fatal("reviewed Task was not merged", task)
	}
	if len(h.comments) != 1 {
		t.Fatal("expected one merge comment", h.comments)
	}
	comment := h.comments[0]
	requireText(t, comment, "## Task review: g1/t1", "Verdict: pass", "1. [minor] t1.txt:1 — All fields\n   First evidence\n   Trigger: First situation\n   Fix: First proposal\n"+
		"2. [minor] t1.txt:2 — Trigger only\n   Second evidence\n   Trigger: Second situation\n"+
		"3. [minor] t1.txt:3 — Fix only\n   Third evidence\n   Fix: Third proposal\n"+
		"4. [minor] t1.txt:4 — No optional fields\n   Fourth evidence\n")
	if strings.Count(comment, "   Trigger:") != 2 || strings.Count(comment, "   Fix:") != 2 {
		t.Fatal("empty optional fields received labels", comment)
	}
}

func caseIssueClosedWhenLastTaskDone(t *testing.T) {
	t.Parallel()
	for _, reviewed := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("review=%t/failure=%t", reviewed, failed), fixtureBubble(func(t *testing.T) {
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
			}))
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

func caseIssueFailureDoesNotBlockMerge(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"edit", "comment"} {
		t.Run(op, fixtureBubble(func(t *testing.T) {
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
		}))
	}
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
