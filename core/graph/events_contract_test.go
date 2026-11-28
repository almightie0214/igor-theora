package graph

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func checkParseGoalSpecBoundaries(t *testing.T) {
	data := specJSON(t, func(g, a map[string]any) {
		delete(g, "id")
		delete(a, "id")
		g["title"] = strings.Repeat("가", 40)
		a["title"] = strings.Repeat("가", 200)
		g["spec"] = strings.Repeat("a", 65536)
		a["touches"] = strings.Fields(strings.Repeat("core/ ", 50))
		g["tasks"] = []any{a, map[string]any{"title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"1"}}}
	})
	g, tasks, edges, err := ParseNewGoalSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Status != ReadyStatus || tasks[1].Status != Pending {
		t.Fatalf("tasks: %+v", tasks)
	}
	if g.ID != "" || tasks[0].GoalID != "" || tasks[0].ID != "1" || tasks[1].ID != "2" || tasks[0].Attempt != 0 || len(tasks[0].Touches) != 50 {
		t.Fatalf("task: %+v", tasks[0])
	}
	if !reflect.DeepEqual(edges, []Edge{{GoalID: "", FromGoal: "", From: "1", To: "2"}}) {
		t.Fatalf("edges: %+v", edges)
	}
}

func checkReviewPassedForCompareTask(t *testing.T) {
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
		{"goal review", Task{ID: "T-9", GoalReview: true, Status: ReadyStatus}, "c", "", Transition{From: ReadyStatus, To: Done, MergedCommit: "c"}},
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

func checkExecutionPausedTransition(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  Task
		event Event
		want  Transition
	}{
		{"stop attempt", Task{ID: "t", Status: Running, Attempt: 3}, Event{Kind: UserStopped}, Transition{From: Running, To: Paused, Attempt: 3, Failure: Interrupted, PauseReason: UserStop}},
		{"stop background review", Task{ID: "T-9", GoalReview: true, Status: ReadyStatus}, Event{Kind: UserStopped, GoalReviewRunning: true}, Transition{From: ReadyStatus, To: Paused, Failure: Interrupted, PauseReason: UserStop}},
		{"restart attempt", Task{ID: "t", Status: Paused, Attempt: 3}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 3}},
		{"restart background review", Task{ID: "T-9", GoalReview: true, Status: Paused}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: ReadyStatus}},
		{"restart review fix", Task{ID: "T-9", GoalReview: true, Status: Paused, Attempt: 2}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 2}},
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
		{ID: "T-9", GoalReview: true, Status: ReadyStatus},
		{ID: "t", Status: Running}, {ID: "t", Status: Running, Attempt: -1},
		{ID: "t", Status: Blocked, BlockedReason: "needs_input: question", Attempt: 2},
		{ID: "t", Status: Blocked, BlockedReason: "closed: ended"},
		{ID: "t", Status: Done, MergedCommit: "published", Attempt: 2},
		{ID: "T-9", GoalReview: true, Status: Done, MergedCommit: "pass"},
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
	for _, task := range []Task{{ID: "t", Status: Paused}, {ID: "t", Status: Paused, Attempt: 2}, {ID: "T-9", GoalReview: true, Status: Paused}} {
		if _, err := Next(task, Event{Kind: ExecutionStarted}); err == nil {
			t.Fatalf("started without dependencies: %+v", task)
		}
		for _, kind := range []EventKind{AttemptStarted, AttemptSplit, DependenciesDone, UserStopped, Reopen} {
			if _, err := Next(task, Event{Kind: kind, AllDependenciesDone: true}); err == nil {
				t.Fatalf("paused accepted old event %s", kind)
			}
		}
	}
	if _, err := Next(Task{ID: "t", Status: Paused}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}); err == nil {
		t.Fatal("ordinary attempt zero started")
	}

	tr, err := Next(Task{Status: Running, Attempt: 2}, Event{Kind: AttemptFailed, Failure: Interrupted})
	if err != nil || tr.To != ReadyStatus || tr.Attempt != 2 {
		t.Fatalf("old interruption changed: %+v %v", tr, err)
	}
}

func checkNextCoversTransitionTable(t *testing.T) {
	cases := []struct {
		name  string
		task  Task
		event Event
		want  Transition
	}{
		{"dependencies", Task{Status: Pending}, Event{Kind: DependenciesDone, AllDependenciesDone: true}, Transition{From: Pending, To: ReadyStatus}},
		{"dependencies added", Task{Status: ReadyStatus, Attempt: 2}, Event{Kind: DependenciesAdded}, Transition{From: ReadyStatus, To: Pending, Attempt: 2}},
		{"start", Task{Status: ReadyStatus}, Event{Kind: AttemptStarted}, Transition{From: ReadyStatus, To: Running, Attempt: 1}},
		{"merge", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptMerged, Commit: "abc"}, Transition{From: Running, To: Done, Attempt: 1, MergedCommit: "abc"}},
		{"provider unavailable", Task{Status: Running, Attempt: 3}, Event{Kind: AttemptFailed, Failure: ProviderUnavailable}, Transition{From: Running, To: ReadyStatus, Attempt: 3, Failure: ProviderUnavailable}},
		{"provider rejected", Task{Status: Running, Attempt: 3}, Event{Kind: AttemptFailed, Failure: ProviderRejected}, Transition{From: Running, To: ReadyStatus, Attempt: 3, Failure: ProviderRejected}},
		{"conflict pending", Task{Status: Running, Attempt: 3}, Event{Kind: AttemptFailed, Failure: ConflictUnresolved}, Transition{From: Running, To: ReadyStatus, Attempt: 3, Failure: ConflictUnresolved}},
		{"split", Task{Status: Running, Attempt: 2, BlockedReason: "old", MergedCommit: "old"}, Event{Kind: AttemptSplit}, Transition{From: Running, To: Pending, Attempt: 2}},
		{"continued beyond old limit", Task{Status: Running, Attempt: 9}, Event{Kind: AttemptContinued}, Transition{From: Running, To: ReadyStatus, Attempt: 10}},
		{"reopen", Task{Status: Blocked, Attempt: 3, BlockedReason: "closed: replaced"}, Event{Kind: Reopen, AllDependenciesDone: true}, Transition{From: Blocked, To: ReadyStatus}},
		{"reopen waiting", Task{Status: Blocked, BlockedReason: "closed: replaced"}, Event{Kind: Reopen}, Transition{From: Blocked, To: Pending}},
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
			if tc.event.Kind == AttemptFailed {
				if got.Attempt != before.Attempt || ConsumesAttempt(tc.event.Failure) {
					t.Fatal("shared consumption differs from transition", tc.event)
				}
			}
		})
	}
	t.Run("forbidden state event pairs", testForbiddenTransitions)
}

func testForbiddenTransitions(t *testing.T) {
	allowed := map[EventKind]Status{
		DependenciesDone: Pending, DependenciesAdded: ReadyStatus, AttemptStarted: ReadyStatus, AttemptMerged: Running,
		AttemptFailed: Running, AttemptSplit: Running, AttemptContinued: Running, Reopen: Blocked,
	}
	count := 0
	for kind, allowedState := range allowed {
		for _, state := range []Status{Pending, ReadyStatus, Running, Paused, Done, Blocked, "invalid"} {
			if state == allowedState {
				continue
			}
			count++
			t.Run(fmt.Sprintf("%s/%s", state, kind), func(t *testing.T) {
				_, err := Next(Task{Status: state, Attempt: 1}, Event{Kind: kind, Failure: GateFailed, Commit: "abc", AllDependenciesDone: kind != DependenciesAdded})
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

func checkNextRejectsMissingConditions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  Task
		event Event
	}{
		{"deps not done", Task{Status: Pending}, Event{Kind: DependenciesDone}},
		{"added deps already done", Task{Status: ReadyStatus, Attempt: 2}, Event{Kind: DependenciesAdded, AllDependenciesDone: true}},
		{"empty commit", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptMerged}},
		{"retired question failure", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: "needs_input"}},
		{"unknown failure", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: "unknown"}},
		{"retired answer event", Task{Status: Blocked, Attempt: 2, BlockedReason: "needs_input: question"}, Event{Kind: "answer"}},
		{"unknown event", Task{Status: Running, Attempt: 1}, Event{Kind: "unknown"}},
		{"negative attempt", Task{Status: ReadyStatus, Attempt: -1}, Event{Kind: AttemptStarted}},
		{"split without attempt", Task{Status: Running}, Event{Kind: AttemptSplit}},
		{"continue without attempt", Task{Status: Running}, Event{Kind: AttemptContinued}},
		{"continue overflow", Task{Status: Running, Attempt: int(^uint(0) >> 1)}, Event{Kind: AttemptContinued}},
		{"exhausted failure needs its choice", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: GateFailed}},
		{"stopped check is stage failure only", Task{Status: Running, Attempt: 1}, Event{Kind: AttemptFailed, Failure: StoppedCheck}},
		{"split comparison", Task{Status: Running, Attempt: 1, Compare: "{}"}, Event{Kind: AttemptSplit}},
		{"reopen cannot open failure", Task{Status: Blocked, Attempt: 2, BlockedReason: "gate_failed"}, Event{Kind: Reopen, AllDependenciesDone: true}},
		{"reopen cannot open input block", Task{Status: Blocked, BlockedReason: "needs_input: question"}, Event{Kind: Reopen}},
		{"reopen negative attempt", Task{Status: Blocked, Attempt: -1, BlockedReason: "closed: replaced"}, Event{Kind: Reopen}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Next(tc.task, tc.event)
			if err == nil || got != (Transition{}) {
				t.Fatalf("got %+v %v", got, err)
			}
		})
	}
	if ConsumesAttempt(StoppedCheck) || ChooseFailure(StoppedCheck, 0, false) != ChoiceNone {
		t.Fatal("stopped_check must not consume attempt")
	}
}
