package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseCoordinationHistory(t *testing.T) {
	for _, row := range []struct{ name, result, state string }{
		{"empty", "", "blocked"},
		{"selected", `{"action":"retry"}`, "selected"},
		{"stored action", `{"action":"retry","reason":"stored direction"}`, "blocked"},
		{"unparsed result", `{`, "closed"},
		{"paused", `{"action":"close_goal"}`, "paused"},
		{"done", `{"action":"retry"}`, "done"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			f, id := coordinationHistoryFixture(t, row.result, row.state)
			before := f.task("t1")
			selection, err := f.db.ExecutionControl(f.ctx)
			designOK(t, err)
			inputs, err := f.db.TaskInputHistory(f.ctx, ref(before))
			designOK(t, err)
			events, err := f.db.Events(f.ctx, id)
			designOK(t, err)
			original := f.runs("t1")
			originalUsage := runUsage(t, f, id)
			pending, err := f.db.PendingTaskInputs(f.ctx, original[0].ID)
			designOK(t, err)
			if len(pending) != 1 {
				t.Fatal("미전달 입력이 없는 fixture", pending)
			}
			for range 2 {
				returnReader(t, f)
				after := f.runs("t1")
				want := append([]store.Run(nil), original...)
				last := &want[len(want)-1]
				last.Status, last.Failure, last.FinishedAt = "interrupted", graph.Interrupted, f.clock.Now()
				if !reflect.DeepEqual(after, want) || !reflect.DeepEqual(f.task("t1"), before) || runUsage(t, f, id) != originalUsage {
					t.Fatal("역사 종료가 결과·사용량·이력 또는 Task를 바꿈", after, want, f.task("t1"))
				}
				gotSelection, err := f.db.ExecutionControl(f.ctx)
				designOK(t, err)
				gotInputs, err := f.db.TaskInputHistory(f.ctx, ref(before))
				designOK(t, err)
				gotPending, err := f.db.PendingTaskInputs(f.ctx, original[0].ID)
				designOK(t, err)
				gotEvents, err := f.db.Events(f.ctx, id)
				designOK(t, err)
				if !reflect.DeepEqual(selection, gotSelection) || !reflect.DeepEqual(inputs, gotInputs) || !reflect.DeepEqual(pending, gotPending) || !reflect.DeepEqual(events, gotEvents) {
					t.Fatal("역사 종료가 선택·미전달 입력·사건을 바꿈", gotSelection, gotInputs, gotEvents)
				}
				path := filepath.Join(f.dir, ".theora", "worktrees", "maestro", "history.txt")
				if body, err := os.ReadFile(path); err != nil || string(body) != "old work" {
					t.Fatal("옛 worktree를 지움", string(body), err)
				}
			}
		})
	}
	t.Run("read failure", func(t *testing.T) { checkCoordinationHistoryError(t, false) })
	t.Run("write failure", func(t *testing.T) { checkCoordinationHistoryError(t, true) })
}

func coordinationHistoryFixture(t *testing.T, result, state string) (*fixture, int64) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)
	scopeSQL(t, f, "UPDATE tasks SET status='blocked',attempt=1,blocked_reason='internal_error' WHERE goal_id='g1' AND id='t1'")
	inboxFailRun(f, "t1", "implement", graph.InternalError)
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"old question"}`)
	tellTaskInput(t, f, "pending direction")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 2, StartedAt: f.clock.Now()})
	designOK(t, err)
	history, err := f.db.TaskInputHistory(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if len(history) != 1 {
		t.Fatal("사람 답에 연결된 막힘 입력 없음", history)
	}
	designOK(t, f.db.AppendEvent(f.ctx, id, "note", fmt.Sprintf(`{"maestro_trigger":{"kind":"message","input_id":%d,"blocking_run":%d,"blocked_reason":"internal_error"}}`, history[0].ID, f.runs("t1")[0].ID), f.clock.Now()))
	scopeSQL(t, f, "UPDATE runs SET result=? WHERE id=?", result, id)
	scopeSQL(t, f, `INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage,input,output,cached_input) SELECT started_at,'response',id,id,goal_id,task_id,stage,17,4,3 FROM runs WHERE id=?`, id)
	if state != "selected" {
		selectExecution(t, f, "task", "stop", "g1/t1")
	}
	if state == "closed" {
		f.transition("t1", graph.Event{Kind: graph.Close, Reason: "finished elsewhere"})
	} else if state == "paused" || state == "done" {
		scopeSQL(t, f, "UPDATE tasks SET status='ready',attempt=0,blocked_reason=NULL WHERE goal_id='g1' AND id='t1'")
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		event := graph.Event{Kind: graph.UserStopped}
		if state == "done" {
			event = graph.Event{Kind: graph.AttemptMerged, Commit: f.base}
		}
		f.transition("t1", event)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
	designOK(t, f.git.AddWorktree(f.ctx, path, "", f.base))
	f.write(filepath.Join(".theora", "worktrees", "maestro", "history.txt"), "old work")
	f.e = New(f.deps)
	return f, id
}

func checkCoordinationHistoryError(t *testing.T, write bool) {
	f, id := coordinationHistoryFixture(t, `{"action":"retry"}`, "blocked")
	before := f.runs("t1")
	beforeUsage := runUsage(t, f, id)
	if write {
		taskInputSQL(t, f, `CREATE TRIGGER stop_coordination_close BEFORE UPDATE OF status ON runs WHEN NEW.stage='maestro' BEGIN SELECT RAISE(ABORT,'historical close failed'); END`)
	} else {
		scopeSQL(t, f, "UPDATE runs SET started_at='invalid' WHERE id=?", id)
	}
	err := f.e.Reset(f.ctx)
	if err == nil || f.e.reset || write && !strings.Contains(err.Error(), "historical close failed") {
		t.Fatal("역사 조회/종료 실패를 숨김", err, f.e.reset)
	}
	if write {
		if after := f.runs("t1"); !reflect.DeepEqual(before, after) || runUsage(t, f, id) != beforeUsage {
			t.Fatal("종료 실패가 원 run을 바꿈", after)
		}
		taskInputSQL(t, f, "DROP TRIGGER stop_coordination_close")
	} else {
		scopeSQL(t, f, "UPDATE runs SET started_at=? WHERE id=?", f.clock.Now().Format("2006-01-02T15:04:05Z07:00"), id)
	}
	designOK(t, f.e.Reset(f.ctx))
	after := f.runs("t1")
	if last := after[len(after)-1]; last.ID != id || last.Status != "interrupted" || last.Failure != graph.Interrupted || last.Result != before[len(before)-1].Result || runUsage(t, f, last.ID) != beforeUsage {
		t.Fatal("재초기화가 역사 결과를 잃음", last)
	}
}
