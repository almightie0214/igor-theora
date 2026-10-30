package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestFirstModelCycle(t *testing.T) {
	t.Run("first_duplicate_conflict_and_second", checkFirstCycleHistory)
	t.Run("rollback", checkFirstCycleRollback)
	t.Run("reopen_and_attempt_reset", checkFirstCycleReopen)
	t.Run("notice_candidate_reads", checkCycleNoticeReads)
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"stopped", `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`},
		{"stale_generation", `UPDATE tasks SET command_generation=2 WHERE goal_id='g' AND id='a'`},
		{"comparison", `UPDATE tasks SET compare='{}' WHERE goal_id='g' AND id='a'`},
		{"wrong_attempt", `UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`},
		{"closed", `UPDATE tasks SET status='blocked',blocked_reason='closed' WHERE goal_id='g' AND id='a'`},
		{"succeeded_source", `UPDATE runs SET status='succeeded',failure=NULL WHERE stage='capture'`},
		{"open_source", `UPDATE runs SET status='running',failure=NULL WHERE stage='capture'`},
		{"child_source", `UPDATE runs SET parent_run=id WHERE stage='capture'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ref, plan, at := cycleFixture(t)
			if _, err := s.db.Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			if err := s.RecordModelTurn(context.Background(), ref, plan, at); err == nil {
				t.Fatal("invalid source was accepted")
			}
			if after := goalUpdateSnapshot(t, s); after != before {
				t.Fatal("rejected cycle changed stored state")
			}
		})
	}
	for _, chain := range []string{`null`, `[]`, `{}`, `bad`} {
		t.Run("invalid_chain_"+chain, func(t *testing.T) {
			s, ref, plan, at := cycleFixture(t)
			plan.Chain = json.RawMessage(chain)
			if err := s.RecordModelTurn(context.Background(), ref, plan, at); err == nil {
				t.Fatal("invalid chain was accepted")
			}
			if events, err := s.Events(context.Background(), plan.SourceRun); err != nil || len(events) != 0 {
				t.Fatalf("invalid chain left events: %+v %v", events, err)
			}
		})
	}
}

func checkCycleNoticeReads(t *testing.T) {
	s, ref, plan, at := cycleFixture(t)
	ctx := context.Background()
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	appendNoticeInputs(t, s, plan.SourceRun, at, `{}`, `{"model_cycle":null}`, `{"model_cycle":42}`, `{"model_cycle":[]}`, `{"model_cycle":"{}"}`, ` { "model_\u0063ycle" : {} } `)
	cycles, err := s.ModelCycles(ctx)
	if err != nil || len(cycles) != 2 {
		t.Fatalf("escaped cycle and invalid types: %+v %v", cycles, err)
	}
	for _, size := range []int{0, 512} {
		if _, err := s.db.Exec(`WITH RECURSIVE n(x) AS (SELECT 1 WHERE ?>0 UNION ALL SELECT x+1 FROM n WHERE x<?)
		 INSERT INTO events(run_id,at,kind,payload) SELECT ?,?,'note',json_object('text',hex(zeroblob(2048))) FROM n`, size, size, plan.SourceRun, timestamp(at)); err != nil {
			t.Fatal(err)
		}
		got, err := s.ModelCycleNotices(ctx)
		if err != nil || len(got) != len(cycles) {
			t.Fatalf("notice count: %+v %v", got, err)
		}
		for i, notice := range got {
			if notice.Key != fmt.Sprintf("model-cycle:%d", cycles[i].Seq) || notice.SourceRun != plan.SourceRun || !notice.At.Equal(at) || notice.GoalID != ref.GoalID || notice.TaskID != ref.ID {
				t.Fatalf("notice changed source identity: %+v", notice)
			}
		}
	}
	checkNoticePlan(t, s, modelCycleNoticesSQL, "events_model_cycles")
}

func cycleFixture(t *testing.T) (*Store, graph.TaskRef, ModelTurn, time.Time) {
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=1 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	run := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	plan := ModelTurn{SourceRun: run, Attempt: 2, DecisionSeq: 17, SettingsVersion: 4, Generation: 1,
		Chain: json.RawMessage(`[{"Provider":"p","Model":"m"}]`), BasisProvider: "p", BasisModel: "m", BasisIndex: 0, SelectedIndex: 0, Reason: "next", Cycle: true}
	return s, ref, plan, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
}

func checkFirstCycleHistory(t *testing.T) {
	ctx := context.Background()
	s, ref, plan, at := cycleFixture(t)
	if got, err := s.ModelTurn(ctx, ref, 2); err != nil || got != nil {
		t.Fatalf("absent plan: %+v %v", got, err)
	}
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	first, err := s.ModelCycles(ctx)
	if err != nil || len(first) != 1 || first[0].RunID != plan.SourceRun || !first[0].At.Equal(at) {
		t.Fatalf("first source: %+v %v", first, err)
	}
	var payload map[string]map[string]any
	if err := json.Unmarshal([]byte(first[0].Payload), &payload); err != nil || payload["model_cycle"]["source_run"] != float64(plan.SourceRun) || payload["model_cycle"]["decision_seq"] != float64(plan.DecisionSeq) || payload["model_cycle"]["attempt"] != float64(2) {
		t.Fatalf("source payload: %s %v", first[0].Payload, err)
	}
	if err := s.RecordModelTurn(ctx, ref, plan, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	changed := plan
	changed.SettingsVersion++
	if err := s.RecordModelTurn(ctx, ref, changed, at); err == nil {
		t.Fatal("changed plan replaced the source")
	}
	checkCycleApplicationHistory(t, s, ref, plan, at, first)
}

func checkCycleApplicationHistory(t *testing.T, s *Store, ref graph.TaskRef, plan ModelTurn, at time.Time, first []Event) {
	ctx := context.Background()
	got, err := s.ModelTurn(ctx, ref, 2)
	if err != nil || !reflect.DeepEqual(got, &plan) {
		t.Fatalf("fixed plan: %+v %v", got, err)
	}
	if events, err := s.Events(ctx, plan.SourceRun); err != nil || len(events) != 2 {
		t.Fatalf("duplicate wrote events: %+v %v", events, err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "capture", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "failed", graph.InternalError, `{}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	plan.SourceRun, plan.Attempt = id, 3
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	if cycles, err := s.ModelCycles(ctx); err != nil || !reflect.DeepEqual(cycles, first) {
		t.Fatalf("second cycle changed first source: %+v %v", cycles, err)
	}
	if events, err := s.Events(ctx, id); err != nil || len(events) != 1 {
		t.Fatalf("second cycle application history: %+v %v", events, err)
	}
}

func checkFirstCycleRollback(t *testing.T) {
	s, ref, plan, at := cycleFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER deny_model_cycle BEFORE INSERT ON events
 WHEN json_type(NEW.payload,'$.model_cycle')='object' BEGIN SELECT RAISE(ABORT,'cycle denied'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	if err := s.RecordModelTurn(context.Background(), ref, plan, at); err == nil {
		t.Fatal("cycle insert error was lost")
	}
	if after := goalUpdateSnapshot(t, s); after != before {
		t.Fatal("failed cycle left a model plan")
	}
	if _, err := s.db.Exec(`DROP TRIGGER deny_model_cycle`); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordModelTurnTx(context.Background(), tx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if after := goalUpdateSnapshot(t, s); after != before {
		t.Fatal("outer rollback left model history")
	}
}

func checkFirstCycleReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cycle.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=1 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	id := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	plan := ModelTurn{SourceRun: id, Attempt: 2, Generation: 1, Chain: json.RawMessage(`[{}]`), Cycle: true}
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	before, err := s.ModelCycles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "withdrawn"})
	if err := s.Reopen(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkCycleAfterOpen(t, s, ref, plan, at, before)
}

func checkCycleAfterOpen(t *testing.T, s *Store, ref graph.TaskRef, plan ModelTurn, at time.Time, before []Event) {
	ctx := context.Background()
	if after, err := s.ModelCycles(ctx); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("reopen lost source: %+v %v", after, err)
	}
	if got, err := s.ModelTurn(ctx, ref, 2); err != nil || !reflect.DeepEqual(got, &plan) {
		t.Fatalf("reopen lost plan: %+v %v", got, err)
	}
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatalf("completed application retry after reset: %v", err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=3 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	plan.SourceRun, plan.Generation = actionRun(t, s, ref, "capture", graph.EmptyCandidate), 3
	if err := s.RecordModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	if after, err := s.ModelCycles(ctx); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("attempt reset allowed another source: %+v %v", after, err)
	}
}
