package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func checkAttemptHumanWaitStops(t *testing.T) {
	for _, row := range []struct {
		attemptAdmissionCase
		prior bool
	}{
		{attemptAdmissionCase: attemptAdmissionCase{name: "stop before first wait", stop: true, stopped: true}},
		{attemptAdmissionCase: attemptAdmissionCase{name: "stop preserves fixed wait", stop: true, stopped: true}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "paused is not selection stop", stop: true, mutation: `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`, message: "current running Task execution"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "different attempt is not stop", stop: true, mutation: `UPDATE tasks SET attempt=attempt+1 WHERE goal_id='g' AND id='a'`, message: "current running Task execution"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "retired source is not stop", stop: true, mutation: `INSERT INTO events(run_id,at,kind,payload) SELECT id,started_at,'note','{"operator_action":{"action":"retry"}}' FROM runs WHERE stage='capture'`, message: "current running Task execution"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "applied source is not stop", stop: true, mutation: `INSERT INTO events(run_id,at,kind,payload) SELECT id,started_at,'note','{"attempt_applied":{}}' FROM runs WHERE stage='capture'`, message: "current running Task execution"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "SQL error survives stop", stop: true, mutation: `ALTER TABLE runs RENAME COLUMN finished_at TO missing_finished_at`, message: "no such column"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "source parse error survives stop", stop: true, mutation: `UPDATE runs SET result='{' WHERE stage='capture'`, syntax: true}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "auxiliary root cannot wait", stop: true, mutation: `UPDATE runs SET stage='advisor' WHERE stage='capture'`, message: "terminal failed Task execution root"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "forged source cannot wait", stop: true, mutation: `UPDATE events SET payload=json_set(payload,'$.attempt_advice.source_run',-1) WHERE json_type(payload,'$.attempt_advice')='object'`, message: "failure source identity"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "stored wait parse error", mutation: `UPDATE events SET payload=json_set(payload,'$.answer_wait.started_at','broken') WHERE json_type(payload,'$.answer_wait')='object'`, message: "decode answer wait"}, prior: true},
		{attemptAdmissionCase: attemptAdmissionCase{name: "real wait write error", mutation: `CREATE TRIGGER reject_wait BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.answer_wait')='object' BEGIN SELECT RAISE(ABORT,'wait write failed'); END`, message: "wait write failed"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref, source, event := attemptHumanStore(t)
			ctx := context.Background()
			child, question := storedFailureHuman(t, s, source, event)
			var wait AnswerWait
			if row.prior {
				var err error
				wait, err = s.BeginAnswerWait(ctx, source, designAt(), 20*time.Minute)
				if err != nil || wait.ID != question {
					t.Fatal(wait, err)
				}
			}
			if row.stop {
				state, err := s.TaskExecution(ctx, ref)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: "g/a", ExpectedGeneration: state.Generation}); err != nil {
					t.Fatal(err)
				}
			}
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			checkAttemptWaitFailure(t, s, source, child, row.attemptAdmissionCase)
			if row.stopped && row.prior {
				same, err := s.TaskAnswerWait(ctx, ref)
				if err != nil || same != wait {
					t.Fatal("stop discarded wait", same, wait, err)
				}
			}
		})
	}
}

func checkAttemptWaitFailure(t *testing.T, s *Store, source, child int64, row attemptAdmissionCase) {
	before := make(map[int64][]Event)
	for _, id := range []int64{source, child} {
		events, err := s.Events(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		before[id] = events
	}
	out, err := s.BeginAnswerWait(context.Background(), source, designAt().Add(time.Hour), time.Hour)
	checkAttemptAdviceAdmissionError(t, row, err)
	if out != (AnswerWait{}) {
		t.Fatal("rejected wait returned a deadline", out)
	}
	for id, events := range before {
		after, err := s.Events(context.Background(), id)
		if err != nil || !reflect.DeepEqual(events, after) {
			t.Fatal("rejected wait changed source, question or deadline", id, after, err)
		}
	}
}
