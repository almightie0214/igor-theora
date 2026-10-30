package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type attemptAdmissionCase struct {
	name, mutation, message string
	stop, stopped, syntax   bool
}

func checkAttemptAdviceAdmissionStops(t *testing.T) {
	for _, follow := range []bool{false, true} {
		name := "start"
		if follow {
			name = "answer follow-up"
		}
		t.Run(name, func(t *testing.T) {
			for _, row := range []attemptAdmissionCase{
				{name: "real selection stop", stop: true, stopped: true},
				{name: "selected stale generation", mutation: `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`, message: "generation changed"},
				{name: "selected paused", mutation: `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`, message: "running Task attempt"},
				{name: "stopped paused", stop: true, mutation: `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`, message: "running Task attempt"},
				{name: "selected different attempt", mutation: `UPDATE tasks SET attempt=attempt+1 WHERE goal_id='g' AND id='a'`, message: "read current failure execution"},
				{name: "SQL error after stop", stop: true, mutation: `ALTER TABLE goals RENAME TO unavailable_goals`, message: "no such table"},
				{name: "source parse error after stop", stop: true, mutation: `UPDATE runs SET result='{' WHERE stage='capture'`, syntax: true},
			} {
				t.Run(row.name, func(t *testing.T) { checkAttemptAdviceAdmissionCase(t, follow, row) })
			}
		})
	}
}

func checkAttemptAdviceAdmissionCase(t *testing.T, follow bool, row attemptAdmissionCase) {
	s, ref, source, event := attemptHumanStore(t)
	ctx := context.Background()
	var child int64
	if follow {
		child, _ = storedFailureHuman(t, s, source, event)
		if err := s.Tell(ctx, ref, "actual answer", "human"); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.TaskExecution(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if row.stop {
		if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "task", Action: "stop", Target: "g/a", ExpectedGeneration: state.Generation}); err != nil {
			t.Fatal(err)
		}
	}
	if row.mutation != "" {
		if _, err := s.db.Exec(row.mutation); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Events(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if follow {
		_, err = s.ContinueAttemptAdvice(ctx, ref, source, child, state.Generation, designAt())
	} else {
		_, err = s.StartAttemptAdvice(ctx, ref, source, state.Generation, designAt())
	}
	checkAttemptAdviceAdmissionError(t, row, err)
	after, readErr := s.Events(ctx, source)
	if readErr != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("rejected admission changed source", after, readErr)
	}
}

func checkAttemptAdviceAdmissionError(t *testing.T, row attemptAdmissionCase, err error) {
	if err == nil || errors.Is(err, ErrTaskInputStopped) != row.stopped {
		t.Fatalf("wrong admission outcome: %v", err)
	}
	if row.message != "" && !strings.Contains(err.Error(), row.message) {
		t.Fatalf("lost real admission error: %v", err)
	}
	var syntax *json.SyntaxError
	if row.syntax && !errors.As(err, &syntax) {
		t.Fatalf("lost source JSON error: %v", err)
	}
}
