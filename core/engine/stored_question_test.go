package engine

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStoredQuestionReader(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"implement", "merge"} {
		for _, answered := range []bool{false, true} {
			t.Run(stage+fmt.Sprint(answered), func(t *testing.T) {
				t.Parallel()
				checkStoredQuestionHistory(t, stage, answered)
			})
		}
	}
}

func storedQuestionHistory(t *testing.T, stage string, answered bool) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	taskInputSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	var a *attemptState
	if stage == "implement" {
		_, a = seedRestartAttempt(t, f)
	} else {
		a = seedMergeReady(t, f)
		if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.FinishRun(f.ctx, a.runID, "interrupted", graph.Interrupted, `{"question":"保存済み質問"}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	taskInputSQL(t, f, fmt.Sprintf(`UPDATE runs SET status='failed',failure='needs_input' WHERE id=%d`, a.runID))
	appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"stored_question": true, "human_question": map[string]string{"summary": "保存済み質問", "instruction": "선택", "reason": "needs_input"}}, f.clock.Now())
	taskInputSQL(t, f, `UPDATE tasks SET status='paused',blocked_reason='',pause_reason='answer_wait' WHERE goal_id='g1' AND id='t1'`)
	if answered {
		// These are existing records, not a request to write a new answer to an old run.
		appendRestartEvent(t, f, a.runID, agent.Note, map[string]any{"operator_answer": agent.OperatorAnswer{Question: "保存済み質問", Answer: "큐 답 원문"}}, f.clock.Now())
		taskInputSQL(t, f, fmt.Sprintf(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_run,source_question,source_event) VALUES('g1','t1','human_answer','큐 답 원문','2026-10-06T00:00:00Z',%d,(SELECT seq FROM events WHERE run_id=%d AND payload LIKE '%%stored_question%%'),(SELECT MAX(seq) FROM events WHERE run_id=%d))`, a.runID, a.runID, a.runID))
	}
	return f, a
}

func checkStoredQuestionHistory(t *testing.T, stage string, answered bool) {
	f, a := storedQuestionHistory(t, stage, answered)
	beforeTask := f.task("t1")
	beforeSelection, err := f.db.TaskExecution(f.ctx, ref(a.task))
	if err != nil {
		t.Fatal(err)
	}
	beforeRuns := f.runs("t1")
	beforeEvents, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	beforeInputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	afterSelection, err := other.TaskExecution(f.ctx, ref(a.task))
	if err != nil || !reflect.DeepEqual(beforeTask, f.task("t1")) || beforeSelection != afterSelection {
		t.Fatal("initialization changed historical task or selection", beforeTask, f.task("t1"), beforeSelection, afterSelection, err)
	}
	afterEvents, err := other.Events(f.ctx, a.runID)
	if err != nil || !reflect.DeepEqual(beforeEvents, afterEvents) {
		t.Fatal("historical events changed", beforeEvents, afterEvents, err)
	}
	afterInputs, err := other.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || !reflect.DeepEqual(beforeInputs, afterInputs) {
		t.Fatal("historical input identity changed", beforeInputs, afterInputs, err)
	}
	if !reflect.DeepEqual(beforeRuns, f.runs("t1")) {
		t.Fatal("historical runs changed")
	}
	checkStoredQuestionRows(t, f, a, answered, beforeEvents, afterInputs)
}

func checkStoredQuestionRows(t *testing.T, f *fixture, a *attemptState, answered bool, events []store.Event, inputs []store.TaskInput) {
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	if err != nil || len(questions) != map[bool]int{false: 1, true: 0}[answered] {
		t.Fatal("stored marker question read", questions, err)
	}
	if answered {
		if len(inputs) != 1 || inputs[0].Kind != "human_answer" {
			t.Fatal("stored input missing", inputs)
		}
		requireText(t, inputs[0].Body, "Human question ", `"stored_question":true`, `"summary":"保存済み質問"`, "Answer source event ", "큐 답 원문")
	} else {
		last := events[len(events)-1]
		want := store.HumanQuestion{Seq: last.Seq, RunID: a.runID, Summary: "保存済み質問", Instruction: "선택", Reason: "needs_input", Display: "保存済み質問\nneeds_input\n선택", At: last.At}
		if !reflect.DeepEqual(questions, []store.HumanQuestion{want}) {
			t.Fatal("stored question source missing", questions, want)
		}
	}
}
