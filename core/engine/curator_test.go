package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newCurator(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Curator = Role{Provider: "codex", Model: "curator", ContextTokens: 166667}
	f.e = New(f.deps)
	f.provider.set("lessons/curator", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Test batch waiting for operator"})), nil
	})
	f.write(".theora/roles/curator/agent.md", strings.Repeat("Update the lessons file only. ", 180))
	return f
}

func curatorRun(t *testing.T, f *fixture, goal, task, stage, base string, findings []agent.Finding, running bool) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: goal, TaskID: task, Attempt: 1, Round: 1, Stage: stage, BaseCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if !running {
		finishCuratorRun(t, f, id, base, findings)
	}
	return id
}

func finishCuratorRun(t *testing.T, f *fixture, id int64, base string, findings []agent.Finding) {
	data, _ := json.Marshal(map[string]any{"base_commit": base, "findings": findings})
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func curatorGoal(t *testing.T, f *fixture, id string) {
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: "Fixture", Spec: "Fixture"}, []graph.Task{{GoalID: id, ID: "lessons", Title: "Fixture", Spec: "Fixture", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
}

func closeCuratorGoal(t *testing.T, f *fixture, id string) {
	if _, err := f.db.CloseGoal(f.ctx, id, "Closed in test", "human"); err != nil {
		t.Fatal(err)
	}
}

func checkCurator(t *testing.T, f *fixture) {
	f.e.mu.Lock()
	defer f.e.mu.Unlock()
	f.e.collectCurator()
	if err := f.e.checkCurator(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func waitCurator(t *testing.T, f *fixture) {
	f.e.mu.Lock()
	j := f.e.curator
	f.e.mu.Unlock()
	if j == nil {
		return
	}
	select {
	case err := <-j.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("curator did not finish: ", f.log.String())
	}
	f.e.mu.Lock()
	f.e.curator = nil
	f.e.mu.Unlock()
}

func curatorTasks(t *testing.T, f *fixture) []graph.Task {
	goals, err := f.db.Goals(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var result []graph.Task
	for _, g := range goals {
		if !curatorTask(g.ID) {
			continue
		}
		tasks, err := f.db.Tasks(f.ctx, g.ID)
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, tasks...)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Seq < result[j].Seq })
	return result
}

var batchFinding = agent.Finding{File: "src/a.go", Summary: "Check behavior", Reason: "Missing boundary check"}

func TestCuratorGoalAfterGoalDone(t *testing.T) {
	t.Parallel()
	t.Run("done and release", func(t *testing.T) {
		f := newCurator(t)
		f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			return writeSubmit("t1.txt", fmt.Sprintf("implemented %d\n", n)), nil
		})
		f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
			// A passing review still records a nonblocking finding for the curator.
			return response(toolCall("submit_review", map[string]any{"verdict": "pass", "findings": []agent.Finding{{Severity: "minor", File: "t1.txt", Summary: "Check behavior", Reason: "Nonblocking note"}}, "summary": "Accept with a note"})), nil
		})
		f.done()
		f.waitJobs()
		tasks := curatorTasks(t, f)
		if len(tasks) != 1 {
			t.Fatalf("tasks=%+v logs=%s", tasks, f.log.String())
		}
		first := tasks[0]
		reviews := runsAt(f.runs("t1"), "review")
		wantID := fmt.Sprintf("theora-lessons-%d-0", reviews[0].ID)
		if first.GoalID != wantID || first.ID != "lessons" || len(first.Touches) != 1 || first.Touches[0] != lessonsFile || !strings.Contains(first.Spec, "새 through는 `"+fmt.Sprint(reviews[0].ID)+".0`") {
			t.Fatalf("registered task: %+v", first)
		}
		release := curatorRun(t, f, first.GoalID, "lessons", "release", "", []agent.Finding{batchFinding}, false)
		closeCuratorGoal(t, f, first.GoalID)
		checkCurator(t, f)
		waitCurator(t, f)
		tasks = curatorTasks(t, f)
		if len(tasks) != 2 || tasks[1].GoalID != fmt.Sprintf("theora-lessons-%d-0", release) || !strings.Contains(tasks[1].Spec, first.GoalID+"/lessons run") {
			t.Fatalf("release batch: %+v", tasks)
		}
		checkCurator(t, f)
		waitCurator(t, f)
		if len(curatorTasks(t, f)) != 2 {
			t.Fatal("duplicate batch")
		}
	})
	for _, mode := range []string{"no findings", "reserved review", "open batch", "through"} {
		t.Run(mode, func(t *testing.T) {
			f := newCurator(t)
			goal, task := "g1", "t1"
			findings := []agent.Finding{batchFinding}
			if mode == "reserved review" {
				goal, task = "theora-test", "lessons"
				curatorGoal(t, f, goal)
			}
			if mode == "no findings" {
				findings = nil
			}
			if mode == "open batch" {
				curatorGoal(t, f, "theora-lessons-1-0")
			}
			id := curatorRun(t, f, goal, task, "review", "", findings, false)
			if mode == "through" {
				commitLessons(f, strings.Replace(lessonsAtPrepare, "10.0", fmt.Sprintf("%d.0", id), 1), "Set through")
			}
			checkCurator(t, f)
			closeCuratorGoal(t, f, "g1")
			checkCurator(t, f)
			waitCurator(t, f)
			want := 0
			if mode == "open batch" {
				want = 1
			}
			if len(curatorTasks(t, f)) != want {
				t.Fatalf("unexpected batch: %+v", curatorTasks(t, f))
			}
		})
	}
}

func TestCuratorWaitsForRunningReview(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"review", "release"} {
		t.Run(stage, func(t *testing.T) {
			f := newCurator(t)
			early := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding}, false)
			slow := curatorRun(t, f, "g1", "t1", stage, "", nil, true)
			late := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding}, false)
			checkCurator(t, f)
			closeCuratorGoal(t, f, "g1")
			checkCurator(t, f)
			waitCurator(t, f)
			tasks := curatorTasks(t, f)
			if len(tasks) != 1 || tasks[0].GoalID != fmt.Sprintf("theora-lessons-%d-0", early) {
				t.Fatalf("crossed running boundary: %+v", tasks)
			}
			finishCuratorRun(t, f, slow, "", []agent.Finding{batchFinding})
			closeCuratorGoal(t, f, tasks[0].GoalID)
			checkCurator(t, f)
			waitCurator(t, f)
			tasks = curatorTasks(t, f)
			if len(tasks) != 2 || tasks[1].GoalID != fmt.Sprintf("theora-lessons-%d-0", late) || !strings.Contains(tasks[1].Spec, fmt.Sprintf("run %d #0", slow)) || strings.Contains(tasks[1].Spec, fmt.Sprintf("run %d #0", early)) {
				t.Fatalf("lost out-of-order review: %+v", tasks)
			}
		})
	}
}

func TestCuratorSpecCutsAtFindingLimit(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	findings := make([]agent.Finding, 64)
	for i := range findings {
		findings[i] = agent.Finding{File: strings.Repeat("文", 201), Summary: strings.Repeat("長", 301), Reason: strings.Repeat("界", 1201)}
	}
	run := curatorRun(t, f, "g1", "t1", "review", "", findings, false)
	checkCurator(t, f)
	closeCuratorGoal(t, f, "g1")
	checkCurator(t, f)
	waitCurator(t, f)
	tasks := curatorTasks(t, f)
	if len(tasks) != 1 {
		t.Fatalf("tasks=%+v", tasks)
	}
	pos, ok := curatorGoalPos(tasks[0].GoalID)
	if !ok || pos.run != run || pos.index < 1 || pos.index >= 63 || len(tasks[0].Spec) > 60<<10 || !utf8.ValidString(tasks[0].Spec) {
		t.Fatalf("limit/position: %v bytes=%d", pos, len(tasks[0].Spec))
	}
	checkCuratorRuneLimits(t, tasks[0].Spec)
	if !strings.Contains(tasks[0].Spec, fmt.Sprintf("run %d #%d", run, pos.index)) || strings.Contains(tasks[0].Spec, fmt.Sprintf("run %d #%d]", run, pos.index+1)) {
		t.Fatal("id is not last included finding")
	}
	closeCuratorGoal(t, f, tasks[0].GoalID)
	checkCurator(t, f)
	waitCurator(t, f)
	tasks = curatorTasks(t, f)
	if len(tasks) != 2 || !strings.Contains(tasks[1].Spec, fmt.Sprintf("1. [g1/t1 run %d #%d]", run, pos.index+1)) {
		t.Fatal("next batch did not start at next index")
	}
}

func checkCuratorRuneLimits(t *testing.T, spec string) {
	for _, field := range []struct {
		char string
		n    int
	}{{"文", 200}, {"長", 300}, {"界", 1200}} {
		if !strings.Contains(spec, strings.Repeat(field.char, field.n)) || strings.Contains(spec, strings.Repeat(field.char, field.n+1)) {
			t.Errorf("rune limit %s", field.char)
		}
	}
}

func TestCuratorSpecMarksReceivedLessons(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	absent := f.base
	base := commitLessons(f, lessonsAtPrepare, "Prepare lessons")
	curatorRun(t, f, "g1", "t1", "prepare", base, nil, false)
	review := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding}, false)
	release := curatorRun(t, f, "g1", "t1", "release", "", []agent.Finding{batchFinding}, false)
	curatorGoal(t, f, "g2")
	curatorRun(t, f, "g2", "lessons", "prepare", absent, nil, false)
	missing := curatorRun(t, f, "g2", "lessons", "review", "", []agent.Finding{batchFinding}, false)
	commitLessons(f, strings.Replace(strings.Replace(lessonsAtPrepare, "first_type", "renamed_type", 1), "10.0", "0.0", 1), "Rename on head")
	checkCurator(t, f)
	closeCuratorGoal(t, f, "g1")
	checkCurator(t, f)
	waitCurator(t, f)
	tasks := curatorTasks(t, f)
	if len(tasks) != 1 {
		t.Fatalf("tasks=%+v", tasks)
	}
	spec := tasks[0].Spec
	for _, want := range []string{fmt.Sprintf("run %d #0] src/a.go: Check behavior\n   받은 교훈: first_type, second_type", review), fmt.Sprintf("run %d #0] src/a.go: Check behavior\n   받은 교훈: 없음", release), fmt.Sprintf("run %d #0] src/a.go: Check behavior\n   받은 교훈: 없음", missing), "(e)", "Merged 목록의 id", "Don't·Fix", "재발 목록"} {
		if !strings.Contains(spec, want) {
			t.Errorf("missing %q in %s", want, spec)
		}
	}
}

func TestCuratorStartsAfterFinishedBatches(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"closed", "done"} {
		t.Run(status, func(t *testing.T) {
			f := newCurator(t)
			run := curatorRun(t, f, "g1", "t1", "review", "", []agent.Finding{batchFinding, batchFinding, batchFinding}, false)
			commitLessons(f, strings.Replace(lessonsAtPrepare, "10.0", fmt.Sprintf("%d.0", run), 1), "Old through")
			id := fmt.Sprintf("theora-lessons-%d-1", run)
			curatorGoal(t, f, id)
			if status == "closed" {
				closeCuratorGoal(t, f, id)
			} else {
				task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: id, ID: "lessons"})
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: f.base}} {
					if err := f.e.transition(f.ctx, task, event); err != nil {
						t.Fatal(err)
					}
					task, err = f.db.Task(f.ctx, ref(task))
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			checkCurator(t, f)
			closeCuratorGoal(t, f, "g1")
			checkCurator(t, f)
			waitCurator(t, f)
			tasks := curatorTasks(t, f)
			if len(tasks) != 2 || tasks[1].GoalID != fmt.Sprintf("theora-lessons-%d-2", run) || !strings.Contains(tasks[1].Spec, fmt.Sprintf("1. [g1/t1 run %d #2]", run)) || strings.Contains(tasks[1].Spec, fmt.Sprintf("run %d #1]", run)) {
				t.Fatalf("batch start: %+v", tasks)
			}
		})
	}
}
