package engine

import (
	"context"
	"encoding/json"
	"reflect"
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

func TestRelevantPrepareRestartKeepsSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode  string
		calls int
	}{{"changed", 2}, {"off", 2}, {"empty", 1}, {"fresh", 2}} {
		t.Run(tc.mode, func(t *testing.T) {
			mode := tc.mode
			t.Parallel()
			f, a, _ := newJudgeInput(t, "t1")
			if mode == "empty" {
				a.task.Spec, a.task.Touches = "Check behavior", nil
			}
			j := &testJudge{}
			if mode == "empty" {
				j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
					answers := map[string]float64{}
					for _, q := range qs {
						answers[q.ID] = .1
					}
					return answers, nil
				}
			}
			f.deps.Judge = j
			f.e = New(f.deps)
			_, first := prepareJudge(t, f, a)
			section, lessons, base := a.packet.RelevantFiles, a.lessons, a.base
			if j.calls != tc.calls || first.BaseCommit != base || (section == "") != (mode == "empty") {
				t.Fatalf("initial selection: %+v calls=%d", first, j.calls)
			}
			j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				answers := map[string]float64{}
				for _, q := range qs {
					answers[q.ID] = .99
				}
				return answers, nil
			}
			if mode == "off" {
				f.deps.Judge = nil
			}
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=99 -->\nChanged digest")
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.ReadyStatus {
				t.Fatalf("prepare restart did not reset in the same attempt: %+v", task)
			}
			if mode == "fresh" {
				f.commit(map[string]string{"src/f00.go": "package src\nfunc NewDeclaration() {}\n"})
				f.moveMain("HEAD")
				if err := f.git.RemoveWorktree(f.ctx, a.worktree, a.branch); err != nil {
					t.Fatal(err)
				}
			}
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			restarted := f.e.newAttempt(a.task, nil)
			// A later prepare with no selection must not erase the earlier record.
			seedJudgeRun(t, f, restarted, "prepare", 1, "interrupted", `{"base_commit":"unrelated"}`)
			_, second := prepareJudge(t, f, restarted)
			if mode == "fresh" && restarted.base == base {
				t.Fatal("test did not change the worktree base")
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if section != "" {
					requireText(t, requestText(req), section)
				} else if strings.Contains(requestText(req), "# Relevant files") {
					t.Fatal("empty snapshot gained a file section")
				}
				return writeSubmit("src/f00.go", "package src\nfunc Changed() {}\n"), nil
			})
			if err := f.e.stage(f.ctx, restarted, "implement", func() error { return f.e.implement(f.ctx, restarted) }); err != nil {
				t.Fatal(err)
			}
			checkRelevantRestart(t, f, restarted, first, second, section, lessons, j.calls)
		})
	}
}

func checkRelevantRestart(t *testing.T, f *fixture, a *attemptState, first, second *relevantNote, section, lessons string, calls int) {
	wantCalls := 2
	if first.Selection == "no_targets" {
		wantCalls = 1
	}
	if calls != wantCalls || a.lessons != lessons || a.packet.RelevantFiles != section || !reflect.DeepEqual(first, second) {
		t.Fatalf("restart changed selection: first=%+v second=%+v calls=%d", first, second, calls)
	}
	note, base, err := f.e.relevantRecord(f.ctx, a)
	if err != nil || base != first.BaseCommit || !reflect.DeepEqual(note, first) {
		t.Fatalf("selection/base not retained: %+v %s %v", note, base, err)
	}
	rows, err := f.db.JudgeUsageBy(f.ctx, "")
	if err != nil || rows["g1"].Requests != int64(wantCalls) || rows["g1"].InputTokens != int64(99*wantCalls) {
		t.Fatalf("restart added judge usage: %v %v", rows, err)
	}
}

func TestGoalReviewPacketListsTaskRanges(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"base.txt"}}, {ID: "t2", Touches: []string{"base.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	// Keep t2 out of admission until the other Goal has merged, regardless of sorting.
	f.transition("t2", graph.Event{Kind: graph.Close, Reason: "wait for interleaved edit"})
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
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "t15"})
		if err != nil {
			t.Fatal(err)
		}
		return task.Status == graph.Done
	})
	f.transition("t2", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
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
