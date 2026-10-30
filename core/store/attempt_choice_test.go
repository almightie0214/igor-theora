package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptChoice(t *testing.T) {
	t.Run("continue atomic and repeat", checkAttemptContinue)
	t.Run("continue refusals", checkAttemptContinueRefusals)
	t.Run("pending source and malformed notes", checkAttemptPending)
	t.Run("past failure queue authority", checkAttemptChoiceQueue)
}

func storedContinueChoice(t *testing.T, s *Store, ref graph.TaskRef, failure graph.Failure) (int64, int64, ModelTurn) {
	ctx := context.Background()
	id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", failure, "{}")
	event, err := s.RecordAttemptAdvice(ctx, ref, id, designAt())
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, id, event.Seq, "failure", event.Payload, designAt())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(advisorValue{RequestID: event.Seq, Verdict: "continue", CallID: "continue-submit", Reason: "new approach", Instruction: "keep original result"})
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), Usage{}, designAt()); err != nil {
		t.Fatal(err)
	}
	items, err := s.Decisions(ctx, ref)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	execution, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan := ModelTurn{SourceRun: id, DecisionSeq: items[0].Seq, Attempt: 2, Generation: execution.Generation,
		Chain: json.RawMessage(`[{"Provider":"p","Model":"m"}]`), BasisIndex: 0, SelectedIndex: 0, Cycle: true}
	return id, items[0].Seq, plan
}

func checkAttemptContinue(t *testing.T) {
	for _, row := range []struct {
		name    string
		failure graph.Failure
		compare bool
	}{
		{"capture empty", graph.EmptyCandidate, false},
		{"capture internal", graph.InternalError, false},
		{"capture exhausted conflict", graph.MergeConflict, false},
		{"fixed comparison", graph.EmptyCandidate, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "choice.sqlite3")
			s, ref := newSplitStore(t, path, false)
			if row.compare {
				if _, err := s.db.Exec(`UPDATE tasks SET compare='fixed arm' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			source, seq, plan := storedContinueChoice(t, s, ref, row.failure)
			plan.Cycle = !row.compare
			ctx := context.Background()
			if pending, err := s.PendingAttemptChoice(ctx, ref); err != nil || pending != source {
				t.Fatal(pending, err)
			}
			if err := s.AttemptChoiceCurrent(ctx, ref, source); err != nil {
				t.Fatal(err)
			}
			before, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ApplyAttemptContinue(ctx, ref, source, seq, plan, designAt()); err != nil {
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
			checkAttemptContinueStored(t, s, ref, before, plan)
		})
	}
}

func checkAttemptContinueStored(t *testing.T, s *Store, ref graph.TaskRef, before graph.Task, plan ModelTurn) {
	ctx := context.Background()
	got, err := s.Task(ctx, ref)
	before.Status, before.Attempt = graph.ReadyStatus, 2
	if err != nil || !reflect.DeepEqual(before, got) {
		t.Fatal(got, err)
	}
	stored, err := s.ModelTurn(ctx, ref, 2)
	if err != nil || !reflect.DeepEqual(stored, &plan) {
		t.Fatal(stored, err)
	}
	if pending, err := s.PendingAttemptChoice(ctx, ref); err != nil || pending != 0 {
		t.Fatal(pending, err)
	}
	snapshot := executionCommandSnapshot(t, s)
	if err := s.ApplyAttemptContinue(ctx, ref, plan.SourceRun, plan.DecisionSeq, plan, designAt()); err != nil {
		t.Fatal(err)
	}
	if executionCommandSnapshot(t, s) != snapshot {
		t.Fatal("duplicate changed graph")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.attempt_applied')='object'`, 1)
	wantCycle := int64(0)
	if plan.Cycle {
		wantCycle = 1
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.model_cycle')='object'`, wantCycle)
}

func checkAttemptContinueRefusals(t *testing.T) {
	for _, row := range []struct {
		name, mutation string
		wrongPlan      bool
	}{
		{"stop", `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`, false},
		{"stale generation", `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`, false},
		{"definition", `UPDATE tasks SET spec='changed' WHERE goal_id='g' AND id='a'`, false},
		{"paused", `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`, false},
		{"closed", `UPDATE tasks SET status='blocked',blocked_reason='closed: user' WHERE goal_id='g' AND id='a'`, false},
		{"wrong plan decision", "", true},
		{"plan failure", `CREATE TRIGGER deny_continue BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.model_turn')='object' BEGIN SELECT RAISE(ABORT,'plan failed'); END`, false},
		{"cycle failure", `CREATE TRIGGER deny_continue BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.model_cycle')='object' BEGIN SELECT RAISE(ABORT,'cycle failed'); END`, false},
		{"transition failure", `CREATE TRIGGER deny_continue BEFORE UPDATE OF status ON tasks BEGIN SELECT RAISE(ABORT,'transition failed'); END`, false},
		{"applied failure", `CREATE TRIGGER deny_continue BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.attempt_applied')='object' BEGIN SELECT RAISE(ABORT,'applied failed'); END`, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "reject.sqlite3"), false)
			source, seq, plan := storedContinueChoice(t, s, ref, graph.EmptyCandidate)
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			if row.wrongPlan {
				plan.DecisionSeq++
			}
			before := executionCommandSnapshot(t, s)
			if err := s.ApplyAttemptContinue(context.Background(), ref, source, seq, plan, designAt()); err == nil {
				t.Fatal("invalid continue accepted")
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("partial application")
			}
			inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.attempt_applied')='object' OR json_type(payload,'$.model_turn')='object' OR json_type(payload,'$.model_cycle')='object'`, 0)
		})
	}
}

func checkAttemptPending(t *testing.T) {
	for _, row := range []struct {
		name, note string
		reject     bool
	}{
		{"unconfirmed", "", false},
		{"invalid request type", `{"attempt_advice":42}`, true},
		{"invalid applied type", `{"attempt_applied":42}`, true},
		{"wrong applied source", `{"attempt_applied":{"source_run":999,"decision_seq":1,"verdict":"continue","attempt":2}}`, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "pending.sqlite3"), false)
			ctx := context.Background()
			if id, err := s.PendingAttemptChoice(ctx, ref); err != nil || id != 0 {
				t.Fatal(id, err)
			}
			source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.InternalError, "{}")
			if _, err := s.RecordAttemptAdvice(ctx, ref, source, designAt()); err != nil {
				t.Fatal(err)
			}
			if row.note != "" {
				if _, err := s.db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, source, timestamp(designAt()), row.note); err != nil {
					t.Fatal(err)
				}
			}
			id, err := s.PendingAttemptChoice(ctx, ref)
			if row.reject {
				if err == nil {
					t.Fatal("invalid note treated as absent", id)
				}
				return
			}
			if err != nil || id != source {
				t.Fatal(id, err)
			}
			if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`); err != nil {
				t.Fatal(err)
			}
			if err := s.AttemptChoiceCurrent(ctx, ref, source); err == nil {
				t.Fatal("stale dispatch accepted")
			}
		})
	}
}
