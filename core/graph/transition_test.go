package graph

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNextCoversTransitionTable(t *testing.T) {
	cases := []struct {
		name  string
		task  Task
		event Event
		want  Transition
	}{
		{"dependencies", Task{Status: Pending}, Event{Kind: DependenciesDone, AllDependenciesDone: true}, Transition{From: Pending, To: ReadyStatus}},
		{"start", Task{Status: ReadyStatus}, Event{Kind: AttemptStarted}, Transition{From: ReadyStatus, To: Running, Attempt: 1}},
		{"merge", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptMerged, Commit: "abc"}, Transition{From: Running, To: Done, Attempt: 1, MergedCommit: "abc"}},
		{"failure", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: GateFailed, MaxAttempts: 3}, Transition{From: Running, To: ReadyStatus, Attempt: 2, Failure: GateFailed}},
		{"exhausted", Task{Status: Running, Attempt: 3}, Event{Kind: AttemptFailed, Failure: GateFailed, MaxAttempts: 3}, Transition{From: Running, To: Blocked, Attempt: 3, Failure: GateFailed, Reason: "gate_failed"}},
		{"reset", Task{Status: Running, Attempt: 2}, Event{Kind: Reset}, Transition{From: Running, To: ReadyStatus, Attempt: 2, Failure: Interrupted}},
		{"dirty", Task{Status: Running, Attempt: 2}, Event{Kind: DirtyWaitExceeded}, Transition{From: Running, To: Blocked, Attempt: 2, Reason: "main_checkout_dirty"}},
		{"question", Task{Status: Running, Attempt: 2}, Event{Kind: AttemptFailed, Failure: NeedsInput, Question: "which?", MaxAttempts: 3}, Transition{From: Running, To: Blocked, Attempt: 2, Failure: NeedsInput, Reason: "needs_input: which?"}},
		{"retry", Task{Status: Blocked, Attempt: 3, BlockedReason: "gate_failed"}, Event{Kind: Retry, AllDependenciesDone: true}, Transition{From: Blocked, To: ReadyStatus}},
		{"retry waiting", Task{Status: Blocked, Attempt: 0, BlockedReason: "closed: replaced"}, Event{Kind: Retry}, Transition{From: Blocked, To: Pending}},
		{"answer", Task{Status: Blocked, Attempt: 2, BlockedReason: "needs_input: which?"}, Event{Kind: Answer}, Transition{From: Blocked, To: ReadyStatus, Attempt: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.task
			got, err := Next(tc.task, tc.event)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
			if !reflect.DeepEqual(before, tc.task) {
				t.Fatal("Next mutated task")
			}
		})
	}
	t.Run("forbidden state event pairs", testForbiddenTransitions)
}

func testForbiddenTransitions(t *testing.T) {
	allowed := map[EventKind]Status{
		DependenciesDone: Pending, AttemptStarted: ReadyStatus, AttemptMerged: Running,
		AttemptFailed: Running, Reset: Running, DirtyWaitExceeded: Running, Retry: Blocked, Answer: Blocked,
	}
	count := 0
	for kind, allowedState := range allowed {
		for _, state := range []Status{Pending, ReadyStatus, Running, Done, Blocked, "invalid"} {
			if state == allowedState {
				continue
			}
			count++
			t.Run(fmt.Sprintf("%s/%s", state, kind), func(t *testing.T) {
				_, err := Next(Task{Status: state, Attempt: 1}, Event{Kind: kind, Failure: GateFailed, MaxAttempts: 3, Commit: "abc", AllDependenciesDone: true})
				if !errors.Is(err, ErrTransitionNotAllowed) || !strings.Contains(err.Error(), string(state)+" -> ") {
					t.Fatalf("want from/to rejection, got %v", err)
				}
			})
		}
	}
	if count < 10 {
		t.Fatal("fewer than 10 forbidden transitions")
	}
}

func TestAttemptCountingRules(t *testing.T) {
	free := []Failure{Interrupted, ProviderUnavailable, ProviderRejected, NeedsInput}
	for _, failure := range free {
		got, err := Next(Task{Status: Running, Attempt: 3}, Event{Kind: AttemptFailed, Failure: failure, MaxAttempts: 3, Question: "choose"})
		want := ReadyStatus
		if failure == NeedsInput {
			want = Blocked
		}
		if err != nil || got.Attempt != 3 || got.To != want {
			t.Fatalf("%s: %+v %v", failure, got, err)
		}
	}
	paid := []Failure{NoSubmit, EmptyCandidate, GateFailed, ReviewRejected, MergeConflict, MergedGateFailed, MergeRaced, BudgetExhausted, CompactionFailed, NoProgress, ToolDenied, InternalError}
	for _, failure := range paid {
		for attempt := 1; attempt <= 3; attempt++ {
			got, err := Next(Task{Status: Running, Attempt: attempt}, Event{Kind: AttemptFailed, Failure: failure, MaxAttempts: 3})
			want := Transition{From: Running, To: ReadyStatus, Attempt: attempt + 1, Failure: failure}
			if attempt == 3 {
				want.To, want.Attempt, want.Reason = Blocked, 3, string(failure)
			}
			if err != nil || got != want {
				t.Fatalf("%s/%d: got %+v %v; want %+v", failure, attempt, got, err, want)
			}
		}
	}
	for _, tc := range []struct {
		task  Task
		event Event
		want  int
	}{
		{Task{Status: Running, Attempt: 2}, Event{Kind: Reset}, 2},
		{Task{Status: Blocked, Attempt: 3}, Event{Kind: Retry, AllDependenciesDone: true}, 0},
		{Task{Status: Blocked, Attempt: 2, BlockedReason: "needs_input: choose"}, Event{Kind: Answer}, 2},
		{Task{Status: ReadyStatus, Attempt: 2}, Event{Kind: AttemptStarted}, 2},
	} {
		got, err := Next(tc.task, tc.event)
		if err != nil || got.Attempt != tc.want {
			t.Fatalf("got %+v %v; want attempt %d", got, err, tc.want)
		}
	}
}

func TestNextRejectsMissingConditions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  Task
		event Event
	}{
		{"deps not done", Task{Status: Pending}, Event{Kind: DependenciesDone}},
		{"empty commit", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptMerged}},
		{"empty question", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: NeedsInput, MaxAttempts: 3}},
		{"unknown failure", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: "unknown", MaxAttempts: 3}},
		{"no limit", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: GateFailed}},
		{"wrong block reason", Task{Status: Blocked}, Event{Kind: Answer}},
		{"unknown event", Task{Status: Running, Attempt: 1}, Event{Kind: "unknown"}},
		{"negative attempt", Task{Status: ReadyStatus, Attempt: -1}, Event{Kind: AttemptStarted}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Next(tc.task, tc.event)
			if err == nil || got != (Transition{}) {
				t.Fatalf("got %+v %v", got, err)
			}
		})
	}
}
