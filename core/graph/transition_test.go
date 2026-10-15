package graph

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestReviewPassedForCompareTask(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		task         Task
		commit, rule string
		want         Transition
	}{
		{"compare", Task{ID: "p1-a", Compare: `{"pair":1}`, Status: Running, Attempt: 1}, "c", "", Transition{From: Running, To: Done, Attempt: 1, MergedCommit: "c"}},
		{"ordinary running", Task{ID: "t", Status: Running, Attempt: 1}, "c", "invalid_goal_review_pass", Transition{}},
		{"empty commit", Task{Compare: "{}", Status: Running, Attempt: 1}, "", "invalid_goal_review_pass", Transition{}},
		{"blank commit", Task{Compare: "{}", Status: Running, Attempt: 1}, "  ", "invalid_goal_review_pass", Transition{}},
		{"goal review", Task{ID: "goal-review", Status: ReadyStatus}, "c", "", Transition{From: ReadyStatus, To: Done, MergedCommit: "c"}},
		{"no attempt", Task{Compare: "{}", Status: Running}, "c", "running_without_attempt", Transition{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Next(tc.task, Event{Kind: ReviewPassed, Commit: tc.commit})
			if got != tc.want {
				t.Fatalf("got %+v; want %+v", got, tc.want)
			}
			if tc.rule == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var invalid *EventError
				if !errors.As(err, &invalid) || invalid.Rule != tc.rule {
					t.Fatalf("got %v; want %s", err, tc.rule)
				}
			}
		})
	}
	for _, state := range []Status{Pending, ReadyStatus, Done, Blocked} {
		if _, err := Next(Task{Compare: "{}", Status: state, Attempt: 1}, Event{Kind: ReviewPassed, Commit: "c"}); !errors.Is(err, ErrTransitionNotAllowed) {
			t.Fatalf("state %s: %v", state, err)
		}
	}
}

func TestExecutionPausedTransition(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  Task
		event Event
		want  Transition
	}{
		{"stop attempt", Task{ID: "t", Status: Running, Attempt: 3}, Event{Kind: UserStopped}, Transition{From: Running, To: Paused, Attempt: 3, Failure: Interrupted}},
		{"stop background review", Task{ID: "goal-review", Status: ReadyStatus}, Event{Kind: UserStopped, GoalReviewRunning: true}, Transition{From: ReadyStatus, To: Paused, Failure: Interrupted}},
		{"restart attempt", Task{ID: "t", Status: Paused, Attempt: 3}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 3}},
		{"restart background review", Task{ID: "goal-review", Status: Paused}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: ReadyStatus}},
		{"restart review fix", Task{ID: "goal-review", Status: Paused, Attempt: 2}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.task
			got, err := Next(tc.task, tc.event)
			if err != nil || got != tc.want || !reflect.DeepEqual(tc.task, before) {
				t.Fatalf("got %+v, %v; want %+v; input=%+v", got, err, tc.want, tc.task)
			}
		})
	}
	for _, task := range []Task{
		{ID: "t", Status: Pending}, {ID: "t", Status: ReadyStatus},
		{ID: "goal-review", Status: ReadyStatus}, // no live review
		{ID: "t", Status: Running}, {ID: "t", Status: Running, Attempt: -1},
		{ID: "t", Status: Blocked, BlockedReason: "needs_input: question", Attempt: 2},
		{ID: "t", Status: Blocked, BlockedReason: "closed: ended"},
		{ID: "t", Status: Done, MergedCommit: "published", Attempt: 2},
		{ID: "goal-review", Status: Done, MergedCommit: "pass"},
	} {
		before := task
		for _, kind := range []EventKind{UserStopped, ExecutionStarted} {
			if tr, err := Next(task, Event{Kind: kind, AllDependenciesDone: true}); err == nil || tr != (Transition{}) {
				t.Fatalf("accepted %+v %s: %+v", task, kind, tr)
			}
		}
		if !reflect.DeepEqual(task, before) {
			t.Fatal("rejected event mutated task")
		}
	}
	for _, task := range []Task{{ID: "t", Status: Paused}, {ID: "t", Status: Paused, Attempt: 2}, {ID: "goal-review", Status: Paused}} {
		if _, err := Next(task, Event{Kind: ExecutionStarted}); err == nil {
			t.Fatalf("started without dependencies: %+v", task)
		}
		for _, kind := range []EventKind{AttemptStarted, Reset, DependenciesDone, UserStopped, Retry, Answer} {
			if _, err := Next(task, Event{Kind: kind, AllDependenciesDone: true}); err == nil {
				t.Fatalf("paused accepted old event %s", kind)
			}
		}
	}
	if _, err := Next(Task{ID: "t", Status: Paused}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}); err == nil {
		t.Fatal("ordinary attempt zero started")
	}
	// An old interruption still returns ready, never paused.
	tr, err := Next(Task{Status: Running, Attempt: 2}, Event{Kind: AttemptFailed, Failure: Interrupted, MaxAttempts: 3})
	if err != nil || tr.To != ReadyStatus || tr.Attempt != 2 {
		t.Fatalf("old interruption changed: %+v %v", tr, err)
	}
}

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
		AttemptFailed: Running, Reset: Running, Retry: Blocked, Answer: Blocked,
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
	free := []Failure{Interrupted, ProviderUnavailable, ProviderRejected, NeedsInput, ConflictUnresolved}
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
