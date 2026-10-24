package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func landingFixture(t *testing.T, review, design, definition, checker bool) *fixture {
	tasks := oneTask()
	if review {
		tasks = append(tasks, graph.Task{ID: "t2", Touches: []string{"t2.txt"}})
	}
	f := newFixture(t, tasks, nil)
	if design {
		updateDesign(t, f, "착륙 뒤 앱의 Task 표를 확인한다.\n")
	}
	if definition {
		f.base = f.commit(map[string]string{"theora.check.json": `{"run_allow":[["fixture"]]}`})
		f.moveMain(f.base)
	}
	if checker {
		f.deps.Roles.Checker = Role{Provider: "codex", Model: "checker", ContextTokens: 166667}
	}
	f.e = New(f.deps)
	return f
}

func caseCheckRequestBeforeCompletion(t *testing.T) {
	t.Parallel()
	for _, review := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "goal-review"}[review], func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, review, true, true, true)
			last, stage := "t1", "merge"
			if review {
				last, stage = "goal-review", "goal_review"
			}
			executionSQL(t, f, `CREATE TRIGGER hold_done BEFORE UPDATE OF status ON tasks
				WHEN NEW.id='`+last+`' AND NEW.status='done'
				BEGIN SELECT RAISE(ABORT,'hold landing completion'); END`)
			waitLandingError(t, f, "hold landing completion")
			requests := landingRequests(t, f)
			if len(requests) != 1 || f.task(last).Status == graph.Done {
				t.Fatalf("request must precede completion: %+v %+v", requests, f.task(last))
			}
			run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: last}, stage)
			if err != nil || run.Status != "succeeded" || requests[0].RunID != run.ID {
				t.Fatalf("request not on durable completion run: %+v %+v %v", requests, run, err)
			}
			checkLandingPending(t, f, 0)
			f.cancel()
			f.waitJobs()
			f.ctx, f.cancel = context.WithCancel(f.waitCtx)
			t.Cleanup(f.cancel)
			executionSQL(t, f, "DROP TRIGGER hold_done")
			f.e = New(f.deps)
			f.done()
			checkLandingPending(t, f, 1)
			if after := landingRequests(t, f); len(after) != 1 || after[0].Seq != requests[0].Seq {
				t.Fatalf("restart duplicated request: %+v", after)
			}
		})
	}
}

func caseCheckRequestConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                             string
		design, definition, checker, fix bool
	}{
		{name: "no definition", design: true, checker: true},
		{name: "no design", definition: true, checker: true},
		{name: "checker off", design: true, definition: true},
		{name: "linked fix without design", definition: true, checker: true, fix: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, tc.design, tc.definition, tc.checker)
			if tc.fix {
				id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: f.clock.Now()})
				if err != nil {
					t.Fatal(err)
				}
				if err := f.db.AppendEvent(f.ctx, id, "note", `{"fix_goal":"g1"}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{"cards":[]}`, store.Usage{}, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			f.done()
			want := 0
			if tc.fix {
				want = 1
			} else {
				requireText(t, f.log.String(), "landing check: none g1")
			}
			if got := landingRequests(t, f); len(got) != want {
				t.Fatalf("request conditions: %+v", got)
			}
			checkLandingPending(t, f, want)
		})
	}
}

func caseCheckAlreadyDone(t *testing.T) {
	t.Parallel()
	f := landingFixture(t, false, true, true, false)
	f.done()
	f.waitJobs()
	f.deps.Roles.Checker = Role{Provider: "codex", Model: "checker", ContextTokens: 166667}
	f.e = New(f.deps)
	f.tick()
	if got := landingRequests(t, f); len(got) != 0 {
		t.Fatalf("historical Goal requested: %+v", got)
	}
	checkLandingPending(t, f, 0)
}

type checkReadGit struct {
	Git
	cause error
}

func (g checkReadGit) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if name == "theora.check.json" {
		return nil, g.cause
	}
	return g.Git.FileAt(ctx, commit, name)
}

func caseCheckDefinitionReadFailure(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"definition read", "request write"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, true, true, true)
			cause := "check boundary failed"
			if source == "definition read" {
				f.e.deps.Git = checkReadGit{Git: f.git, cause: errors.New(cause)}
			} else {
				executionSQL(t, f, `CREATE TRIGGER reject_check BEFORE INSERT ON events
					WHEN json_extract(NEW.payload,'$.landing_check_request') IS NOT NULL
					BEGIN SELECT RAISE(ABORT,'check boundary failed'); END`)
			}
			waitLandingError(t, f, cause)
			if f.task("t1").Status == graph.Done || len(landingRequests(t, f)) != 0 {
				t.Fatal("check boundary failure did not block completion")
			}
			f.waitJobs()
			if source == "request write" {
				executionSQL(t, f, "DROP TRIGGER reject_check")
			}
			f.e = New(f.deps)
			f.done()
			checkLandingPending(t, f, 1)
		})
	}
}

func caseCheckDefinitionAtMergedHead(t *testing.T) {
	t.Parallel()
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "checkout only", true: "added by Task"}[committed], func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, true, false, true)
			definition := `{"run_allow":[["fixture"]]}`
			f.write("theora.check.json", definition)
			if committed {
				f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return writeSubmit("theora.check.json", definition), nil
				})
			}
			f.done()
			want := 0
			if committed {
				want = 1
			}
			checkLandingPending(t, f, want)
		})
	}
}

func waitLandingError(t *testing.T, f *fixture, text string) {
	for {
		if err := f.e.Tick(f.ctx); err != nil {
			if !strings.Contains(err.Error(), text) {
				t.Fatalf("unexpected completion failure: %v", err)
			}
			return
		}
		select {
		case <-f.woken:
		case <-f.ctx.Done():
			t.Fatalf("completion failure did not arrive: %s", f.log.String())
		}
	}
}

func landingRequests(t *testing.T, f *fixture) []store.Event {
	var requests []store.Event
	tasks, err := f.db.Tasks(f.ctx, f.goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		for _, run := range f.runs(task.ID) {
			events, err := f.db.Events(f.ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				var note struct {
					Goal string `json:"landing_check_request"`
				}
				if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Goal == f.goalID {
					requests = append(requests, event)
				}
			}
		}
	}
	return requests
}

func checkLandingPending(t *testing.T, f *fixture, want int) {
	pending, err := f.db.PendingChecks(f.ctx)
	if err != nil || len(pending) != want {
		t.Fatalf("pending checks: %+v, want %d: %v", pending, want, err)
	}
	if want == 1 && pending[0].GoalID != f.goalID {
		t.Fatalf("wrong requested Goal: %+v", pending)
	}
}
