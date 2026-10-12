package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EGoalReviewFindingsSurviveRestart(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"implement", "review"} {
		t.Run(cut, func(t *testing.T) {
			f := newFixture(t, twoReviewTasks(), nil)
			f.deps.Gate = &goalFixGate{failures: 1}
			f.e = New(f.deps)
			blocked := make(chan struct{})
			f.provider.set("goal-review/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					requireText(t, requestText(req), "# Findings", "Check behavior")
					return goalFixedSubmit("first correction\n", true), nil
				}
				if cut == "implement" && n == 1 {
					close(blocked)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return goalFixedSubmit("second correction\n", false), nil
			})
			taskReviews := 0
			f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if strings.Contains(req.Items[0].Text, "# Goal review") {
					return rejectReview(), nil
				}
				taskReviews++
				requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Needs evidence")
				if cut == "review" && taskReviews == 1 {
					close(blocked)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return passReview(1), nil
			})
			stopped := make(chan error, 1)
			go func() { stopped <- f.e.Run(f.ctx) }()
			awaitSignal(t, blocked)
			f.cancel()
			checkStopped(t, stopped)
			f.ctx, f.cancel = context.WithCancel(context.Background())
			t.Cleanup(f.cancel)
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			a := f.e.continued[taskKey{"g1", "goal-review"}]
			if a == nil || len(a.findings) != 1 || a.findings[0].Summary != "Check behavior" {
				t.Fatalf("restart lost Goal findings: %+v logs=%s", a, f.log.String())
			}
			f.done()
			if f.task("goal-review").Attempt != 1 {
				t.Fatal(f.task("goal-review"))
			}
			if cut == "review" && taskReviews != 2 {
				t.Fatalf("Task review not reopened: %d", taskReviews)
			}
		})
	}
}

func TestGoalReviewPacketListsTaskRanges(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"base.txt"}}, {ID: "t2", Touches: []string{"base.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	f.deps.Limits.MaxParallelTasks = 1
	f.e = New(f.deps)
	other := graph.Goal{ID: "other", Title: "Other", Spec: "Other Goal", Issue: 10}
	if err := f.db.AddGoal(f.ctx, other, []graph.Task{{GoalID: "other", ID: "t15", Title: "Other edit", Spec: "Other edit", Touches: []string{"base.txt"}, Status: graph.Pending}}, []graph.Edge{{GoalID: "other", FromGoal: "g1", From: "t1", To: "t15"}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t15", "t2"} {
		id := id
		f.provider.set(id+"/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("base.txt", id+"\n"), nil
		})
	}
	var packet string
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet = req.Items[0].Text
		return passReview(), nil
	})
	f.done()
	var spans []mergeResult
	for _, id := range []string{"t1", "t2"} {
		run := runsAt(f.runs(id), "merge")[0]
		var value mergeResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			t.Fatal(err)
		}
		spans = append(spans, value)
		requireText(t, packet, id+" "+value.ExpectedOld+".."+value.New, "base.txt")
	}
	middle, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "t15"})
	if err != nil || middle.Status != graph.Done || spans[1].ExpectedOld != middle.MergedCommit || spans[0].New == spans[1].ExpectedOld {
		t.Fatalf("not interleaved: %+v %+v %v", spans, middle, err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	_, ranges, err := f.e.goalReviewPacket(f.ctx, goal, f.task("goal-review").MergedCommit)
	if err != nil || len(ranges) != 2 || ranges[0].To != spans[0].New || ranges[1].From != spans[1].ExpectedOld {
		t.Fatalf("tool authorization: %+v %v", ranges, err)
	}
	if strings.Contains(packet, "t15 ") {
		t.Fatal("other Goal is in review scope")
	}
}
