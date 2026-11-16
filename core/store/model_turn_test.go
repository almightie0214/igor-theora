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
		{"wrong_attempt", `UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`},
		{"closed", `UPDATE tasks SET status='blocked',blocked_reason='closed' WHERE goal_id='g' AND id='a'`},
		{"succeeded_source", `UPDATE runs SET status='succeeded',failure=NULL WHERE stage='capture'`},
		{"open_source", `UPDATE runs SET status='running',failure=NULL WHERE stage='capture'`},
		{"child_source", `UPDATE runs SET parent_run=id WHERE stage='capture'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ref, plan, at := modelTurnFixture(t)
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
	for _, field := range []string{"source", "attempt", "generation"} {
		t.Run("invalid_"+field, func(t *testing.T) {
			s, ref, plan, at := modelTurnFixture(t)
			switch field {
			case "source":
				plan.SourceRun = 0
			case "attempt":
				plan.Attempt = 1
			case "generation":
				plan.Generation = -1
			}
			before := goalUpdateSnapshot(t, s)
			if err := s.seedModelTurn(context.Background(), ref, plan, at); err == nil {
				t.Fatal("invalid position identity was accepted")
			}
			if after := goalUpdateSnapshot(t, s); after != before {
				t.Fatal("rejected position changed stored state")
			}
		})
	}
}

func modelTurnFixture(t *testing.T) (*Store, graph.TaskRef, ModelTurn, time.Time) {
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=1 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	run := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	plan := ModelTurn{SourceRun: run, Attempt: 2, Generation: 1, BasisProvider: "p", BasisModel: "m"}
	return s, ref, plan, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
}

func checkModelTurnHistory(t *testing.T) {
	for _, name := range []string{"ordinary", "comparison", "unknown basis"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s, ref, plan, at := modelTurnFixture(t)
			if name == "comparison" {
				if _, err := s.db.Exec(`UPDATE tasks SET compare='{}' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			if name == "unknown basis" {
				plan.BasisProvider, plan.BasisModel = "", ""
			}
			if got, err := s.ModelTurn(ctx, ref, 2); err != nil || got != nil {
				t.Fatalf("absent plan: %+v %v", got, err)
			}
			if err := s.seedModelTurn(ctx, ref, plan, at); err != nil {
				t.Fatal(err)
			}
			if err := s.seedModelTurn(ctx, ref, plan, at.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			checkModelTurnApplicationHistory(t, s, ref, plan)
			for _, field := range []string{"provider", "model"} {
				changed := plan
				if field == "provider" {
					changed.BasisProvider = "other"
				} else {
					changed.BasisModel = "other"
				}
				before := goalUpdateSnapshot(t, s)
				if err := s.seedModelTurn(ctx, ref, changed, at); err == nil {
					t.Fatal("changed position replaced the source")
				}
				if after := goalUpdateSnapshot(t, s); after != before {
					t.Fatal("rejected position changed stored state")
				}
			}
		})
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
	want := map[string]map[string]any{"model_turn": {
		"source_run": float64(plan.SourceRun), "attempt": float64(plan.Attempt),
		"generation": float64(plan.Generation), "basis_provider": plan.BasisProvider, "basis_model": plan.BasisModel,
	}}
	if err := json.Unmarshal([]byte(events[0].Payload), &payload); err != nil || !reflect.DeepEqual(payload, want) {
		t.Fatalf("source payload: %s %v", events[0].Payload, err)
	}
}

func checkModelTurnRollback(t *testing.T) {
	s, ref, plan, at := modelTurnFixture(t)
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
	plan := ModelTurn{SourceRun: id, Attempt: 2, Generation: 1, BasisProvider: "p", BasisModel: "m"}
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
