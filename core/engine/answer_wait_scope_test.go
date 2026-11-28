package engine

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func seedHumanHistory(t *testing.T, f *fixture) {
	goal, tasks, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "Other history", Spec: "Independent Task"}, []graph.Task{{Title: "history", Spec: "history", Status: graph.Pending, Touches: []string{"history.txt"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	other := graph.TaskRef{GoalID: goal.ID, ID: tasks[0].ID}
	scopeSQL(t, f, "UPDATE tasks SET status='paused',pause_reason='user_stop',attempt=1,execution_selected=0 WHERE goal_id=?", other.GoalID)
	for range 12 {
		var parent int64
		for _, stage := range []string{"implement", "implement", "review"} {
			goal, task := other.GoalID, other.ID
			if parent != 0 {
				goal, task = store.LanesGoal, store.LanesTask
			}
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: goal, TaskID: task, ParentRun: parent, Attempt: 1, Round: 1, Stage: stage, StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			for _, payload := range []string{`{"operator_action":{"action":"reopen"}}`, `{"advisor_question":"unrelated question"}`} {
				if err := f.db.AppendEvent(f.ctx, id, "note", payload, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			payload := fmt.Sprintf(`{"Items":[{"Kind":"message","Role":"user","Text":%q}]}`, strings.Repeat("unrelated request ", 4096))
			if err := f.db.AppendEvent(f.ctx, id, "model_request", payload, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			parent = id
		}
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: other.GoalID, TaskID: other.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedHumanQuestion(f, fmt.Sprint(id)); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "interrupted", graph.Interrupted, "{}", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkHumanAnswerRequestFailure(t *testing.T) {
	synctest.Test(t, bubblecheckHumanAnswerRequestFailure)
}

func bubblecheckHumanAnswerRequestFailure(t *testing.T) {
	f, entered := humanWaitFixture(t)
	continueAttemptChoices(t, f)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	job := f.e.active[taskKey{"G-1", "T-1"}]
	run := runsAt(f.runs("T-1"), "implement")[0]
	scopeSQL(t, f, `CREATE TRIGGER reject_answer_request BEFORE UPDATE OF delivered_run ON task_inputs BEGIN SELECT RAISE(ABORT,'answer delivery failed'); END`)
	humanAnswer(t, f, "T-1")
	awaitAttempt(f, job)
	if f.provider.count("T-1/implementer") != 1 {
		t.Fatal("answer was sent without its durable request")
	}
	next, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: f.task("T-1").Attempt, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	designOK(t, err)
	inputs, err := f.db.PendingTaskInputs(f.ctx, next)
	if err != nil || len(inputs) != 1 || !strings.HasSuffix(inputs[0].Body, chatInterpretationHeader+"사람의 답") {
		t.Fatal("failed request consumed the answer", inputs, err)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	for _, event := range events {
		if event.Kind == "model_request" {
			requests++
		}
	}
	if requests != 1 {
		t.Fatal("failed answer delivery left a partial model request", requests)
	}
	if rows := runsAt(f.runs("T-1"), "implement"); rows[0].Status != "failed" || rows[0].Failure != graph.InternalError || !strings.Contains(rows[0].Result, "answer delivery failed") {
		t.Fatal("answer request storage error was lost", rows)
	}
}

func checkHumanUnrelatedWrite(t *testing.T, f *fixture) {
	tasks, err := f.db.Tasks(f.ctx, "G-2")
	if err != nil || len(tasks) != 1 {
		t.Fatal("unrelated task is missing", tasks, err)
	}
	questions, err := f.db.HumanQuestions(f.ctx, graph.TaskRef{GoalID: "G-2", ID: tasks[0].ID})
	if err != nil || len(questions) != 1 {
		t.Fatal("unrelated question is not current", questions, err)
	}
	writer, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	const payload = `{"unrelated_progress":"stored while target waits"}`
	if err := writer.AppendEvent(f.ctx, questions[0].RunID, "note", payload, f.clock.Now()); err != nil {
		t.Fatal("answer wait blocked independent event storage", err)
	}
	events, err := f.db.Events(f.ctx, questions[0].RunID)
	if err != nil || len(events) == 0 || events[len(events)-1].Payload != payload {
		t.Fatal("independent event did not commit", events, err)
	}
}
