package engine

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalBudgetStopsWholeGoal(t *testing.T) {
	t.Run("idle running sibling", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, twoReviewTasks(), nil)
		f.e.deps.Limits.GoalBudgetUSD = 1
		for _, id := range []string{"T-1", "T-2"} {
			f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		}
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		designOK(t, f.db.AddJudgeCall(f.ctx, store.JudgeCall{At: f.clock.Now(), GoalID: f.goalID, TaskID: "T-1", EstimatedUSD: new(1.0)}))
		designOK(t, f.e.start(f.ctx, ref(f.task("T-2"))))
		for _, id := range []string{"T-1", "T-2", "T-3"} {
			state, err := f.db.TaskExecution(f.ctx, ref(f.task(id)))
			designOK(t, err)
			if state.Selected {
				t.Fatalf("%s still selected", id)
			}
		}
		if f.task("T-1").Status != graph.Paused || len(f.e.active) != 0 {
			t.Fatalf("budget did not cleanly stop running sibling: %+v", f.task("T-1"))
		}
	}))
}

func TestMaxSplitDepthAllowsFirstSplit(t *testing.T) {
	for _, limit := range []int{0, 1} {
		t.Run(strconv.Itoa(limit), fixtureBubble(func(t *testing.T) {
			f, a, source := splitRetryFixture(t, "id corrected")
			f.e.deps.Limits.MaxSplitDepth = limit
			f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				return response(attemptAdviceReply(flowRequestID(req), "split")), nil
			})
			designOK(t, f.e.start(f.ctx, ref(a.task)))
			j := f.e.active[taskKey{f.goalID, "T-1"}]
			if j == nil {
				t.Fatal("choice job not admitted")
			}
			awaitAttempt(f, j)
			designOK(t, f.e.collect(f.ctx))
			if countAttemptAdvice(t, f, source, true) != 1 || f.task("T-1").Status != graph.Pending {
				t.Fatal("first split was blocked")
			}
			count, _, err := f.db.GoalSplitUsage(f.ctx, f.goalID, source)
			designOK(t, err)
			if count != 1 {
				t.Fatalf("applied split count = %d", count)
			}
		}))
	}
}

func TestGoalBudgetAdmission(t *testing.T) {
	for _, tc := range []struct {
		name         string
		limit, spend float64
		stopped      bool
	}{
		{"equal", 1, 1, true}, {"above", 1, 1.25, true},
		{"below", 1, 0.75, false}, {"unlimited", 0, 2, false},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.e.deps.Limits.GoalBudgetUSD = tc.limit
			for range 2 {
				designOK(t, f.db.AddJudgeCall(f.ctx, store.JudgeCall{At: f.clock.Now(), GoalID: f.goalID, TaskID: "T-1", EstimatedUSD: new(tc.spend / 2)}))
			}
			f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
			started := f.e.active[taskKey{f.goalID, "T-1"}] != nil
			state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			if started == tc.stopped || state.Selected == tc.stopped {
				t.Fatalf("started=%t selected=%t stopped=%t", started, state.Selected, tc.stopped)
			}
			inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			if tc.stopped {
				if len(inputs) != 1 || !strings.Contains(inputs[0].Body, "goal_budget_usd") {
					t.Fatalf("missing durable budget explanation: %+v", inputs)
				}
				designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
				again, err := f.db.TaskInputHistory(f.ctx, ref(f.task("T-1")))
				designOK(t, err)
				if len(again) != 1 {
					t.Fatal("deselected admission repeated budget note")
				}
			}
			f.waitJobs()
		}))
	}
}

func TestMaxSplitDepthPausesTask(t *testing.T) {
	t.Run("limit reached", fixtureBubble(func(t *testing.T) {
		f, a, source := splitRetryFixture(t, "id corrected")
		f.e.deps.Limits.MaxSplitDepth = 1
		// An older applied split belongs to this Goal, including splits of other Tasks.
		scopeSQL(t, f, `INSERT INTO decisions(id,run_id,goal_id,task_id,call_id,situation,choice,reason,paths,at) VALUES(1,?,'G-1','T-1','prior-split','failure','split','smaller','[]',?)`, source, f.clock.Now().Format("2006-01-02T15:04:05Z07:00"))
		scopeSQL(t, f, `UPDATE attempt_advice SET applied_verdict='split',applied_decision=1 WHERE run_id=(SELECT MIN(run_id) FROM attempt_advice)`)
		designOK(t, f.e.start(f.ctx, ref(a.task)))
		j := f.e.active[taskKey{f.goalID, "T-1"}]
		if j == nil {
			t.Fatal("choice job not admitted")
		}
		awaitAttempt(f, j)
		designOK(t, f.e.stopTasks(f.ctx))
		designOK(t, f.e.collect(f.ctx))
		state, err := f.db.TaskExecution(f.ctx, ref(a.task))
		designOK(t, err)
		if state.Selected || f.task("T-1").Status != graph.Paused || f.task("T-1").Attempt != a.task.Attempt {
			t.Fatalf("limit did not pause without consuming attempt: %+v %+v", state, f.task("T-1"))
		}
		if f.provider.count("T-1/reviewer") != 0 {
			t.Fatal("split child ran past limit")
		}
		notices, err := f.db.OpenFailureChoiceNotices(f.ctx)
		designOK(t, err)
		last := notices[len(notices)-1]
		if last.Choice != "split_limit_reached" || !strings.Contains(last.Failure, "human inspection") {
			t.Fatalf("missing split-limit inbox notice: %+v", last)
		}
	}))
}
