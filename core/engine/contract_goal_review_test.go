package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"strings"
	"sync"
	"testing"
)

func twoReviewTasks() []graph.Task {
	return []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
}

func caseGoalReviewPassCompletesTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	f.until(func() bool { runs := f.runs("goal-review"); return len(runs) > 0 && runs[0].Status != "running" })
	if runs := f.runs("goal-review"); runs[0].Status != "succeeded" {
		t.Fatalf("first review failed: %+v logs=%s", runs[0], f.log.String())
	}
	f.done()
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	if task.Status != graph.Done || task.Attempt != 0 || len(runs) != 1 || runs[0].Stage != "goal_review" || runs[0].Status != "succeeded" || task.MergedCommit != f.remoteHead() {
		t.Fatalf("pass: %+v %+v", task, runs)
	}
	path, _ := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("attempt tree exists: %v", err)
	}
	calls, body := h.snapshot()
	requireText(t, calls, "comment")
	requireText(t, body, "Task merged: g1/goal-review")
	goal, err := f.e.maestroGoal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(goal.JSON), &data); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"id": data["id"], "goal": map[string]any{"design": "changed after review"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.UpdateGoal(f.ctx, raw, "human"); err == nil || !strings.Contains(err.Error(), "goal_completed") {
		t.Fatal(err)
	}
}

func (g *goalFixGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if strings.Contains(dir, "goal-review") {
		g.mu.Lock()
		g.calls++
		fail := g.calls <= g.failures
		g.mu.Unlock()
		if fail {
			return gate.Report{Passed: false}, nil
		}
	}
	return scriptGate{}.Run(ctx, dir, commands, opts)
}

func caseGoalReviewFindingsFixedInRounds(t *testing.T) {
	t.Parallel()
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprint(retry), func(t *testing.T) {
			f := newFixture(t, twoReviewTasks(), nil)
			g := &goalFixGate{failures: 1}
			f.deps.Gate = g

			if retry {
				f.deps.Limits.MaxFixRounds = 1
			}
			f.e = New(f.deps)
			setGoalFindings(f)
			f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				text := requestText(req)

				first := currentRoundHasFindings(req)
				if n == 0 || (retry && n == 2) {
					requireText(t, text, "# Findings", "Check behavior")
				}
				if n == 0 {

					return writeSubmit("t1.txt", "fixed first\n"), nil
				}
				if n == 1 {
					requireText(t, text, "dispositions")
				}
				return goalFixedSubmit(fmt.Sprintf("fixed %d\n", n), first), nil
			})
			f.done()
			task := f.task("goal-review")
			if task.Attempt < 1 || (retry && task.Attempt != 2) {
				t.Fatal(task)
			}
			runs := f.runs(task.ID)
			if len(runsAt(runs, "goal_review")) != 1 || len(runsAt(runs, "gate")) < 2 || len(runsAt(runs, "review")) != 1 || len(runsAt(runs, "merge")) != 1 {
				t.Fatal(runs)
			}
			if f.remoteHead() != task.MergedCommit {
				t.Fatal("fix not in remote main")
			}
		})
	}
}

type goalFixGate struct {
	mu       sync.Mutex
	calls    int
	failures int
}

func setGoalFindings(f *fixture) {
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Goal review") {
			return rejectReview(), nil
		}
		requireText(f.t, req.Items[0].Text, "# Prior findings", "Check behavior")
		return passReview(1), nil
	})
}

func goalFileFindings(files ...string) codex.Response {
	findings := make([]agent.Finding, 0, len(files))
	for _, file := range files {
		findings = append(findings, agent.Finding{Severity: "blocking", File: file, Summary: "Check behavior", Reason: "Needs evidence", Rule: "DESIGN §14 requires evidence"})
	}
	return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Findings: findings, Summary: "Requires correction", Prior: []agent.PriorFinding{}}))
}

func currentRoundHasFindings(req codex.Request) bool {
	for i := len(req.Items) - 1; i >= 0; i-- {
		item := req.Items[i]
		if item.Kind == "message" && item.Role == "user" {
			return strings.Contains("\n"+item.Text, "\n# Findings\n")
		}
	}
	return false
}

func goalFixedSubmit(body string, roundOne bool, extra ...int) codex.Response {
	dispositions := []agent.Disposition{}
	if roundOne {
		for _, index := range append([]int{1}, extra...) {
			dispositions = append(dispositions, agent.Disposition{Finding: index, Action: "fixed", Reason: "Corrected Goal interaction", Cause: "Task interaction assumption was wrong at shared source; corrected there with no other instances"})
		}
	}
	return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": body}), toolCall("submit", map[string]any{"summary": "Correct Goal interaction", "tests_run": []string{"fixture gate"}, "dispositions": dispositions}))
}
