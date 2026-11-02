package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptChoice(t *testing.T) {
	t.Run("continue atomic and repeat", checkAttemptContinue)
	t.Run("continue refusals", checkAttemptContinueRefusals)
	t.Run("pending source and row constraints", checkAttemptPending)
	t.Run("ordinary transitions cannot bypass choice", checkAttemptTransitionGuard)
}

func storedContinueChoice(t *testing.T, s *Store, ref graph.TaskRef, failure graph.Failure) (int64, ModelTurn) {
	ctx := context.Background()
	id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", failure, "{}")
	if _, err := s.RecordAttemptAdvice(ctx, ref, id, designAt()); err != nil {
		t.Fatal(err)
	}
	execution, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	plan := ModelTurn{SourceRun: id, Attempt: 2, Generation: execution.Generation,
		Chain: json.RawMessage(`[{"Provider":"p","Model":"m"}]`), BasisIndex: 0, SelectedIndex: 0}
	return id, plan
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
			source, plan := storedContinueChoice(t, s, ref, row.failure)
			plan.Cycle = !row.compare
			ctx := context.Background()
			if pending, err := s.PendingAttemptChoice(ctx, ref); err != nil || pending != source {
				t.Fatal(pending, err)
			}
			before, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ApplyAttemptContinue(ctx, ref, source, plan, designAt(), false); err != nil {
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
			checkAttemptContinueStored(t, s, ref, source, before, plan, row.failure)
		})
	}
}

func checkAttemptContinueStored(t *testing.T, s *Store, ref graph.TaskRef, source int64, before graph.Task, plan ModelTurn, failure graph.Failure) {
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
	if err := s.ApplyAttemptContinue(ctx, ref, plan.SourceRun, plan, designAt(), false); err != nil {
		t.Fatal(err)
	}
	if executionCommandSnapshot(t, s) != snapshot {
		t.Fatal("duplicate changed graph")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM attempt_advice WHERE applied_verdict IS NOT NULL`, 1)
	checkRetryNotice(t, s, source, failure)
}

func checkRetryNotice(t *testing.T, s *Store, source int64, failure graph.Failure) {
	notices, err := s.FailureChoiceNotices(context.Background())
	if err != nil || len(notices) != 1 {
		t.Fatalf("retry notice: %+v %v", notices, err)
	}
	n := notices[0]
	if n.SourceRun != source || n.Choice != "continue" || n.Failure != string(failure) || n.Tasks != 0 || n.Fallback {
		t.Fatal("retry notice content", n)
	}
	if !strings.HasPrefix(n.Key, "failure-choice:") || n.At.IsZero() {
		t.Fatal("notice identity", n)
	}
}

func checkAttemptContinueRefusals(t *testing.T) {
	for _, row := range []struct {
		name, mutation string
	}{
		{"stop", `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`},
		{"stale generation", `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`},
		{"definition", `UPDATE tasks SET spec='changed' WHERE goal_id='g' AND id='a'`},
		{"paused", `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`},
		{"closed", `UPDATE tasks SET status='blocked',blocked_reason='closed: user' WHERE goal_id='g' AND id='a'`},
		{"plan failure", `CREATE TRIGGER deny_continue BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.model_turn')='object' BEGIN SELECT RAISE(ABORT,'plan failed'); END`},
		{"transition failure", `CREATE TRIGGER deny_continue BEFORE UPDATE OF status ON tasks BEGIN SELECT RAISE(ABORT,'transition failed'); END`},
		{"applied failure", `CREATE TRIGGER deny_continue BEFORE UPDATE OF applied_verdict ON attempt_advice BEGIN SELECT RAISE(ABORT,'applied failed'); END`},
		{"notice failure", `CREATE TRIGGER deny_continue BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.failure_choice')='object' BEGIN SELECT RAISE(ABORT,'notice failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "reject.sqlite3"), false)
			source, plan := storedContinueChoice(t, s, ref, graph.EmptyCandidate)
			if _, err := s.db.Exec(row.mutation); err != nil {
				t.Fatal(err)
			}
			before := executionCommandSnapshot(t, s)
			if err := s.ApplyAttemptContinue(context.Background(), ref, source, plan, designAt(), false); err == nil {
				t.Fatal("invalid continue accepted")
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("partial application")
			}
			inputCount(t, s.db, `SELECT (SELECT COUNT(*) FROM attempt_advice WHERE applied_verdict IS NOT NULL)+(SELECT COUNT(*) FROM events WHERE json_type(payload,'$.model_turn')='object' OR json_type(payload,'$.failure_choice')='object')`, 0)
		})
	}
}

func checkAttemptPending(t *testing.T) {
	s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "pending.sqlite3"), false)
	ctx := context.Background()
	if id, err := s.PendingAttemptChoice(ctx, ref); err != nil || id != 0 {
		t.Fatal(id, err)
	}
	source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.InternalError, "{}")
	if _, err := s.RecordAttemptAdvice(ctx, ref, source, designAt()); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{
		`command_generation=-1`,
		`applied_verdict='continue'`, `applied_at=at`,
		`applied_decision=0,applied_verdict='continue',applied_at=at`,
		`applied_decision=1,applied_verdict='continue',applied_at=at`,
	} {
		if _, err := s.db.Exec(`UPDATE attempt_advice SET ` + change); err == nil {
			t.Fatal("invalid advice row accepted", change)
		}
	}
	id, err := s.PendingAttemptChoice(ctx, ref)
	if err != nil || id != source {
		t.Fatal(id, err)
	}
}

func seedTransitionChoice(t *testing.T, s *Store, ref graph.TaskRef, source int64, request, retired bool) {
	ctx := context.Background()
	if request {
		if _, err := s.RecordAttemptAdvice(ctx, ref, source, designAt()); err != nil {
			t.Fatal(err)
		}
	}
	if retired {
		if err := s.AppendEvent(ctx, source, "note", `{"operator_action":{"action":"retry"}}`, designAt()); err != nil {
			t.Fatal(err)
		}
		if pending, err := s.PendingAttemptChoice(ctx, ref); err != nil || pending != 0 {
			t.Fatal("retired request became current", pending, err)
		}
	}
}

func checkAttemptTransitionGuard(t *testing.T) {
	for _, row := range []struct {
		name, result                     string
		request, blocked, allow, retired bool
		failure                          graph.Failure
	}{
		{name: "reused number excludes old failure", failure: graph.EmptyCandidate, retired: true, allow: true},
		{name: "reused number excludes old request", failure: graph.EmptyCandidate, request: true, retired: true, allow: true},
		{name: "active reset rejects missing request", failure: graph.EmptyCandidate},
		{name: "active retry rejects missing request", failure: graph.InternalError, blocked: true},
		{name: "request still owns reset", failure: graph.EmptyCandidate, request: true},
		{name: "request still owns retry", failure: graph.EmptyCandidate, request: true, blocked: true},
		{name: "continuation cannot erase source by reset", failure: graph.MergeConflict, result: `{"continue":{"kind":"conflict"}}`},
		{name: "exhausted conflict with leftover continuation", failure: graph.MergeConflict, result: `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict"}}`},
		{name: "fix continuation cannot discard source by reset", failure: graph.GateFailed, result: `{"attempt_end":{"consuming":false}}`},
		{name: "provider remains old policy", failure: graph.ProviderUnavailable, allow: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "guard.sqlite3"), false)
			ctx := context.Background()
			source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", row.failure, row.result)
			seedTransitionChoice(t, s, ref, source, row.request, row.retired)
			if row.blocked {
				if _, err := s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='internal_error' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			task, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			before := executionCommandSnapshot(t, s)
			if row.blocked {
				err = s.Retry(ctx, ref, "human")
			} else {
				tr, nextErr := graph.Next(task, graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted})
				if nextErr != nil {
					t.Fatal(nextErr)
				}
				err = s.ApplyTransition(ctx, ref, tr, designAt())
			}
			if (err == nil) != row.allow {
				t.Fatal("wrong transition outcome", err)
			}
			if !row.allow && before != executionCommandSnapshot(t, s) {
				t.Fatal("rejected bypass changed state")
			}
		})
	}
}
