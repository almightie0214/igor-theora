package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestModelTurn(t *testing.T) {
	t.Run("record and duplicate", checkModelTurnHistory)
	t.Run("rollback", checkModelTurnRollback)
	t.Run("reopen_and_attempt_reset", checkModelTurnReopen)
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
			if err := s.seedModelTurn(context.Background(), ref, plan, at); err == nil {
				t.Fatal("invalid source was accepted")
			}
			if after := goalUpdateSnapshot(t, s); after != before {
				t.Fatal("rejected plan changed stored state")
			}
		})
	}
	for _, chain := range []string{`null`, `[]`, `{}`, `bad`} {
		t.Run("invalid_chain_"+chain, func(t *testing.T) {
			s, ref, plan, at := cycleFixture(t)
			plan.Chain = json.RawMessage(chain)
			if err := s.seedModelTurn(context.Background(), ref, plan, at); err == nil {
				t.Fatal("invalid chain was accepted")
			}
			if events, err := s.Events(context.Background(), plan.SourceRun); err != nil || len(events) != 0 {
				t.Fatalf("invalid chain left events: %+v %v", events, err)
			}
		})
	}
}

func cycleFixture(t *testing.T) (*Store, graph.TaskRef, ModelTurn, time.Time) {
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=1 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	run := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	plan := ModelTurn{SourceRun: run, Attempt: 2, SettingsVersion: 4, Generation: 1,
		Chain: json.RawMessage(`[{"Provider":"p","Model":"m"},{"Provider":"p","Model":"n"}]`), BasisProvider: "p", BasisModel: "m", BasisIndex: 0, SelectedIndex: 1, Reason: "next", Cycle: true}
	return s, ref, plan, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
}

func checkModelTurnHistory(t *testing.T) {
	ctx := context.Background()
	s, ref, plan, at := cycleFixture(t)
	if got, err := s.ModelTurn(ctx, ref, 2); err != nil || got != nil {
		t.Fatalf("absent plan: %+v %v", got, err)
	}
	if err := s.seedModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	checkModelTurnApplicationHistory(t, s, ref, plan)
	if err := s.seedModelTurn(ctx, ref, plan, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	changed := plan
	changed.SettingsVersion++
	if err := s.seedModelTurn(ctx, ref, changed, at); err == nil {
		t.Fatal("changed plan replaced the source")
	}
}

func checkModelTurnApplicationHistory(t *testing.T, s *Store, ref graph.TaskRef, plan ModelTurn) {
	ctx := context.Background()
	got, err := s.ModelTurn(ctx, ref, 2)
	if err != nil || !reflect.DeepEqual(got, &plan) {
		t.Fatalf("fixed plan: %+v %v", got, err)
	}
	if events, err := s.Events(ctx, plan.SourceRun); err != nil || len(events) != 1 {
		t.Fatalf("duplicate wrote events: %+v %v", events, err)
	}
	var payload map[string]map[string]any
	events, err := s.Events(ctx, plan.SourceRun)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &payload); err != nil || payload["model_turn"]["source_run"] != float64(plan.SourceRun) || payload["model_turn"]["attempt"] != float64(2) {
		t.Fatalf("source payload: %s %v", events[0].Payload, err)
	}
}

func checkModelTurnRollback(t *testing.T) {
	s, ref, plan, at := cycleFixture(t)
	before := goalUpdateSnapshot(t, s)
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

func checkModelTurnReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "turn.sqlite3")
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
	if err := s.seedModelTurn(ctx, ref, plan, at); err != nil {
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
	if got, err := s.ModelTurn(ctx, ref, 2); err != nil || !reflect.DeepEqual(got, &plan) {
		t.Fatalf("reopen lost plan: %+v %v", got, err)
	}
	if err := s.seedModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatalf("completed application retry after reset: %v", err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=3 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	plan.SourceRun, plan.Generation = actionRun(t, s, ref, "capture", graph.EmptyCandidate), 3
	if err := s.seedModelTurn(ctx, ref, plan, at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ModelTurn(ctx, ref, 2); err != nil || got.SourceRun != plan.SourceRun {
		t.Fatalf("new source was not recorded: %+v %v", got, err)
	}
}
