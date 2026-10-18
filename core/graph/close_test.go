package graph

import (
	"errors"
	"testing"
)

func TestGoalStatusClosed(t *testing.T) {
	done := Task{Status: Done}
	closed := Task{Status: Blocked, BlockedReason: "closed: replaced"}
	blocked := Task{Status: Blocked, BlockedReason: "gate_failed"}
	for _, tc := range []struct {
		name  string
		tasks []Task
		want  string
	}{
		{"closed", []Task{closed}, "closed"},
		{"closed with done", []Task{done, closed, closed}, "closed"},
		{"ordinary blocked", []Task{blocked, done}, "blocked"},
		{"mixed reasons", []Task{closed, blocked}, "blocked"},
		{"closed and pending", []Task{closed, {Status: Pending}}, "blocked"},
		{"closed and ready", []Task{closed, {Status: ReadyStatus}}, "blocked"},
		{"closed and running", []Task{closed, {Status: Running}}, "blocked"},
		{"not closed prefix", []Task{{Status: Blocked, BlockedReason: "closed:replacement"}}, "blocked"},
		{"done", []Task{done, done}, "done"},
		{"empty", nil, "done"},
		{"pending", []Task{{Status: Pending}}, "open"},
		{"ready", []Task{done, {Status: ReadyStatus}}, "open"},
		{"running", []Task{done, {Status: Running, BlockedReason: "closed: old"}}, "open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := GoalStatus(tc.tasks); got != tc.want {
				t.Fatalf("GoalStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClosePausedTransition(t *testing.T) {
	for _, task := range []Task{
		{ID: "work", Status: Paused, Attempt: 3},
		{ID: "goal-review", Status: Paused, Attempt: 0},
	} {
		tr, err := Next(task, Event{Kind: Close, Reason: "replaced by g2"})
		want := Transition{From: Paused, To: Blocked, Attempt: task.Attempt, Reason: "closed: replaced by g2"}
		if err != nil || tr != want {
			t.Fatalf("close %s: %+v %v, want %+v", task.ID, tr, err, want)
		}
	}
}

func TestClosePausedRejectsBlankReason(t *testing.T) {
	for _, reason := range []string{"", " \t\n"} {
		_, err := Next(Task{Status: Paused, Attempt: 2}, Event{Kind: Close, Reason: reason})
		var invalid *EventError
		if !errors.As(err, &invalid) || invalid.Rule != "missing_close_reason" {
			t.Fatalf("blank reason %q: %v", reason, err)
		}
	}
}

func TestCloseTransition(t *testing.T) {
	for _, status := range []Status{Pending, ReadyStatus, Blocked} {
		task := Task{Status: status, Attempt: 2, BlockedReason: "gate_failed"}
		tr, err := Next(task, Event{Kind: Close, Reason: "replaced by g2"})
		want := Transition{From: status, To: Blocked, Attempt: 2, Reason: "closed: replaced by g2"}
		if err != nil || tr != want {
			t.Fatalf("close %s: %+v %v, want %+v", status, tr, err, want)
		}
	}
	for _, status := range []Status{Running, Done, "invalid"} {
		_, err := Next(Task{Status: status, Attempt: 1}, Event{Kind: Close, Reason: "replaced"})
		if !errors.Is(err, ErrTransitionNotAllowed) {
			t.Fatalf("close %s: %v", status, err)
		}
	}
	for _, reason := range []string{"", " \t\n"} {
		_, err := Next(Task{Status: ReadyStatus}, Event{Kind: Close, Reason: reason})
		var invalid *EventError
		if !errors.As(err, &invalid) || invalid.Rule != "missing_close_reason" {
			t.Fatalf("blank reason: %v", err)
		}
	}
}
