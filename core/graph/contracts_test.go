package graph

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestGoalSpec(t *testing.T) {
	want := strings.Repeat("가", 100*1024)
	goal, _, _, err := ParseGoalSpec(specJSON(t, func(g, _ map[string]any) { g["design"] = want }))
	if err != nil || !goal.DesignSet || goal.Design != want {
		t.Fatalf("large design: err=%v, set=%v, bytes=%d; want %d", err, goal.DesignSet, len(goal.Design), len(want))
	}
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ParseGoalSpecRejectsEachRule", checkParseGoalSpecRejectsEachRule},
		{"ParseGoalSpecBoundaries", checkParseGoalSpecBoundaries},
		{"ParseGoalSpecBriefValues", checkParseGoalSpecBriefValues},
		{"GoalSpecAllowedCoversTouches", checkGoalSpecAllowedCoversTouches},
		{"ParseGoalSpecCrossGoalDeps", checkParseGoalSpecCrossGoalDeps},
		{"RelatedGoals", checkGoalRelatedGoals},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestTaskTransitions(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"NextCoversTransitionTable", checkNextCoversTransitionTable},
		{"NextRejectsMissingConditions", checkNextRejectsMissingConditions},
		{"ExecutionPausedTransition", checkExecutionPausedTransition},
		{"PauseReasons", checkPauseReasons},
		{"ReviewPassedForCompareTask", checkReviewPassedForCompareTask},
		{"ChooseFailure", checkChooseFailure},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkChooseFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure Failure
		retried bool
		compare bool
		want    FailureChoice
	}{
		{"nonconsuming failure", Interrupted, false, false, ChoiceNone},
		{"first exhausted failure", GateFailed, false, false, ChoiceRetry},
		{"comparison retries even after its retry", EmptyCandidate, true, true, ChoiceRetry},
		{"exhausted retry", GateFailed, true, false, ChoiceSplit},
		{"comparison first exhausted failure", ReviewRejected, false, true, ChoiceRetry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ChooseFailure(tc.failure, tc.retried, tc.compare); got != tc.want {
				t.Fatalf("ChooseFailure(%q, %v, %v) = %q; want %q", tc.failure, tc.retried, tc.compare, got, tc.want)
			}
		})
	}
}

func checkPauseReasons(t *testing.T) {
	for _, tc := range []struct {
		name  string
		task  Task
		event Event
		want  Transition
	}{
		{"wait expires", Task{Status: Running, Attempt: 2}, Event{Kind: AnswerWaitExpired}, Transition{From: Running, To: Paused, Attempt: 2, Failure: Interrupted, PauseReason: AnswerWait}},
		{"wait requires attempt", Task{Status: Running}, Event{Kind: AnswerWaitExpired}, Transition{}},
		{"wait requires running", Task{Status: ReadyStatus, Attempt: 2}, Event{Kind: AnswerWaitExpired}, Transition{}},
		{"stop waiting", Task{Status: Paused, Attempt: 2, PauseReason: AnswerWait}, Event{Kind: UserStopped}, Transition{From: Paused, To: Paused, Attempt: 2, Failure: Interrupted, PauseReason: UserStop, FromPauseReason: AnswerWait}},
		{"start stopped", Task{Status: Paused, Attempt: 2, PauseReason: UserStop}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 2, FromPauseReason: UserStop}},
		{"start waiting", Task{Status: Paused, Attempt: 2, PauseReason: AnswerWait}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: Running, Attempt: 2, FromPauseReason: AnswerWait}},
		{"start stopped review", Task{ID: "goal-review", Status: Paused, PauseReason: UserStop}, Event{Kind: ExecutionStarted, AllDependenciesDone: true}, Transition{From: Paused, To: ReadyStatus, FromPauseReason: UserStop}},
		{"close waiting", Task{Status: Paused, Attempt: 2, PauseReason: AnswerWait}, Event{Kind: Close, Reason: "cancelled"}, Transition{From: Paused, To: Blocked, Attempt: 2, Reason: "closed: cancelled", FromPauseReason: AnswerWait}},
		{"close stopped", Task{Status: Paused, Attempt: 2, PauseReason: UserStop}, Event{Kind: Close, Reason: "cancelled"}, Transition{From: Paused, To: Blocked, Attempt: 2, Reason: "closed: cancelled", FromPauseReason: UserStop}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.task
			got, err := Next(tc.task, tc.event)
			if got != tc.want || (err != nil) != (tc.want == (Transition{})) {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
			if !reflect.DeepEqual(before, tc.task) {
				t.Fatal("Next mutated task")
			}
		})
	}
}

func TestTaskReadiness(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ReadyOrderIsDeterministic", checkReadyOrderIsDeterministic},
		{"StartableExcludesOverlappingTouches", checkStartableExcludesOverlappingTouches},
		{"StartableIgnoresSharedPaths", checkStartableIgnoresSharedPaths},
		{"IsolatedTasksSkipTouchBlocking", checkIsolatedTasksSkipTouchBlocking},
		{"ReadyWaitsForOtherGoal", checkReadyWaitsForOtherGoal},
		{"UnfinishedChainLengths", checkUnfinishedChainLengths},
		{"GraphWidthCountsChainStartAndReviewDeps", checkGraphWidthCountsChainStartAndReviewDeps},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestGoalStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"GoalStatus", checkGoalStatus},
		{"GoalStatusClosed", checkGoalStatusClosed},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestExecutionSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ExecutionScope", checkExecutionScope},
		{"ExecutionScopeInvalid", checkExecutionScopeInvalid},
		{"ExecutionCandidates", checkExecutionCandidates},
		{"GoalPriorityGroups", checkGoalPriorityGroups},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestGoalReviewTask(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"WithGoalReview", checkWithGoalReview},
		{"WithGoalReviewSkipsReservedGoals", checkWithGoalReviewSkipsReservedGoals},
		{"ReviewTouches", checkReviewTouches},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestSuggestedTouches(t *testing.T) {
	t.Parallel()
	data := []byte(`{"id":"g","title":"Goal","spec":"z.go core/ core/x.go","tasks":[{"id":"first","title":"First","spec":"other.go","touches":["other.go"]},{"id":"t","title":"Task","spec":"not-core/x.go core/x.go.more /core/x.go core/x.go/child ` + "`core/x.go`" + ` (core/) missing.go"}]}`)
	_, _, _, err := ParseGoalSpec(data)
	got := SuggestTouches(err, data, []string{"core/x.go", "z.go", "other.go"})
	var invalid *SpecError
	if !errors.As(got, &invalid) || invalid.Rule != "touches_required" || invalid.Path != "$.tasks[1].touches" || invalid.Detail != "at least one path is required; 후보: core/x.go, core/, z.go" {
		t.Fatalf("suggestion: %v", got)
	}
	if strings.Contains(got.Error(), "other.go") {
		t.Fatal("used another Task's spec")
	}
	if noPaths := SuggestTouches(err, data, nil); noPaths != err {
		t.Fatalf("empty suggestion changed refusal: %v", noPaths)
	}
	var original *SpecError
	if !errors.As(err, &original) || original.Detail != "at least one path is required" {
		t.Fatal("mutated original error")
	}
	unrelated := &SpecError{"id", "$.id", "invalid id"}
	if SuggestTouches(unrelated, data, []string{"core/x.go"}) != unrelated {
		t.Fatal("annotated other refusal")
	}
}

func checkGoalStatusClosed(t *testing.T) {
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

func checkParseGoalSpecCrossGoalDeps(t *testing.T) {
	for _, tc := range []struct{ deps, rule, path string }{
		{`"other/t1"`, "", ""},
		{`"g/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"a/b/c"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"Other/t1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/t_1"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"bad/id/again"`, "deps_format", "$.tasks[0].deps[0]"},
		{`"other/t1","other/t1"`, "duplicate_edge", "$.tasks[0].deps[1]"},
	} {
		t.Run(tc.deps, func(t *testing.T) {
			data := fmt.Sprintf(`{"id":"g","title":"G","spec":"G","tasks":[{"id":"t2","title":"T","spec":"T","touches":["core/"],"deps":[%s]}]}`, tc.deps)
			_, _, edges, err := ParseGoalSpec([]byte(data))
			if tc.rule == "" {
				if err != nil || !reflect.DeepEqual(edges, []Edge{{"g", "other", "t1", "t2"}}) {
					t.Fatalf("edges=%+v, err=%v", edges, err)
				}
				return
			}
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != tc.rule || se.Path != tc.path {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func checkReadyWaitsForOtherGoal(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "t1", Status: ReadyStatus},
		{GoalID: "b", ID: "a", Status: Pending},
		{GoalID: "b", ID: "z", Status: Pending},
		{GoalID: "b", ID: "t1", Status: Done},
		{GoalID: "b", ID: "zero", Status: ReadyStatus},
	}
	edges := []Edge{{"b", "a", "t1", "a"}, {"b", "", "t1", "z"}}
	if err := Validate(tasks, edges); err != nil {
		t.Fatal(err)
	}
	want := []TaskRef{{GoalID: "a", ID: "t1"}, {GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
		t.Fatalf("before: %+v", got)
	}
	tasks[0].Status = Done
	want = []TaskRef{{GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "a"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
		t.Fatalf("after: %+v", got)
	}
	if err := Validate(tasks[1:], edges); err != nil {
		t.Fatal(err)
	}
	want = []TaskRef{{GoalID: "b", ID: "zero"}, {GoalID: "b", ID: "z"}}
	if got := Ready(tasks[1:], edges); !reflect.DeepEqual(got, want) {
		t.Fatalf("absent: %+v", got)
	}
	duplicate := []Edge{{"b", "", "t1", "z"}, {"b", "b", "t1", "z"}}
	var se *SpecError
	if err := Validate(tasks, duplicate); !errors.As(err, &se) || se.Rule != "duplicate_edge" {
		t.Fatalf("empty source duplicate: %v", err)
	}
	if err := Validate(tasks, []Edge{{"b", "a", "t1", "absent"}}); !errors.As(err, &se) || se.Rule != "missing_dependency" {
		t.Fatalf("missing destination: %v", err)
	}
}

func checkExecutionScope(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "root", Status: ReadyStatus, Touches: []string{"a"}},
		{GoalID: "b", ID: "middle", Status: Pending},
		{GoalID: "b", ID: "last", Status: Pending},
		{GoalID: "b", ID: "finished", Status: Done},
		{GoalID: "b", ID: "closed", Status: Blocked, BlockedReason: "closed: withdrawn"},
	}
	edges := []Edge{{GoalID: "b", FromGoal: "a", From: "root", To: "middle"}, {GoalID: "b", From: "middle", To: "last"}}
	for _, test := range []struct {
		scope   string
		targets []string
		start   bool
		want    []TaskRef
	}{
		{"task", []string{"b/last"}, true, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"task", []string{"b/last"}, false, []TaskRef{{GoalID: "b", ID: "last"}}},
		{"goal", []string{"b"}, false, []TaskRef{{GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"goal", []string{"b"}, true, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"task", []string{"b/finished"}, true, nil},
		{"tasks", []string{"b/last", "b/middle"}, true, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "middle"}, {GoalID: "b", ID: "last"}}},
		{"tasks", []string{"b/last", "a/root"}, false, []TaskRef{{GoalID: "a", ID: "root", Touches: []string{"a"}}, {GoalID: "b", ID: "last"}}},
		{"tasks", []string{"b/middle"}, false, []TaskRef{{GoalID: "b", ID: "middle"}}},
	} {
		got, err := ExecutionScope(tasks, edges, test.scope, test.targets, test.start)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("%+v: got %+v, %v", test, got, err)
		}
	}
	got, err := ExecutionScope(tasks, edges, "project", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got[0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "a" {
		t.Fatal("scope aliases task paths")
	}

	tasks[1].Status = Done
	edges = append(edges, Edge{GoalID: "a", FromGoal: "b", From: "last", To: "root"})
	got, err = ExecutionScope(tasks, edges, "task", []string{"b/last"}, true)
	if err != nil || len(got) != 1 || got[0].ID != "last" {
		t.Fatalf("completed boundary: %+v, %v", got, err)
	}
}

func checkUnfinishedChainLengths(t *testing.T) {
	tasks := []Task{
		{GoalID: "a", ID: "root", Status: ReadyStatus},
		{GoalID: "a", ID: "short", Status: Paused},
		{GoalID: "b", ID: "middle", Status: Pending},
		{GoalID: "b", ID: "blocked", Status: Blocked, BlockedReason: "needs_input: answer"},
		{GoalID: "c", ID: "last", Status: Pending},
		{GoalID: "a", ID: "done", Status: Done},
		{GoalID: "a", ID: "closed", Status: Blocked, BlockedReason: "closed: withdrawn"},
		{GoalID: "a", ID: "tail", Status: Pending},
	}
	edges := []Edge{
		{GoalID: "a", From: "root", To: "short"},
		{GoalID: "b", FromGoal: "a", From: "root", To: "middle"},
		{GoalID: "b", From: "middle", To: "blocked"},
		{GoalID: "c", FromGoal: "b", From: "blocked", To: "last"},
		{GoalID: "a", From: "root", To: "done"},
		{GoalID: "a", From: "root", To: "closed"},
		{GoalID: "a", From: "done", To: "tail"},
		{GoalID: "a", From: "closed", To: "tail"},
	}
	want := map[string]int{"a/root": 3, "a/short": 0, "b/middle": 2, "b/blocked": 1, "c/last": 0, "a/tail": 0}
	if got := ChainLengths(tasks, edges); !reflect.DeepEqual(got, want) {
		t.Fatalf("lengths: %v, want %v", got, want)
	}
	tasks[3].Status, tasks[3].BlockedReason = Blocked, "closed: withdrawn"
	want = map[string]int{"a/root": 1, "a/short": 0, "b/middle": 0, "c/last": 0, "a/tail": 0}
	if got := ChainLengths(tasks, edges); !reflect.DeepEqual(got, want) {
		t.Fatalf("closed boundary: %v, want %v", got, want)
	}
}

func checkGraphWidthCountsChainStartAndReviewDeps(t *testing.T) {
	for _, tc := range []struct {
		name, ids string
		edges     []Edge
		want      Width
		warn      bool
	}{
		{"empty", "", nil, Width{}, false},
		{"single", "a", nil, Width{Tasks: 1, Chain: 1, Start: 1}, false},
		{"independent", "a b c", nil, Width{Tasks: 3, Chain: 1, Start: 3}, false},
		{"chain excludes review", "a b c goal-review", []Edge{
			{GoalID: "g", From: "a", To: "b"},
			{GoalID: "g", From: "b", To: "c"},
			{GoalID: "g", From: "c", To: "goal-review"},
		}, Width{Tasks: 3, Chain: 3, Start: 1}, true},
		{"cross review", "a b c", []Edge{
			{GoalID: "g", FromGoal: "other", From: "goal-review", To: "a"},
		}, Width{Tasks: 3, Chain: 1, Start: 2, ReviewDeps: 1}, true},
		{"external dep excludes chain", "a b c", []Edge{
			{GoalID: "g", FromGoal: "other", From: "b", To: "a"},
			{GoalID: "g", From: "a", To: "b"},
		}, Width{Tasks: 3, Chain: 2, Start: 1}, false},
		{"only review", "goal-review", nil, Width{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tasks []Task
			for _, id := range strings.Fields(tc.ids) {
				tasks = append(tasks, Task{GoalID: "g", ID: id, Status: Pending})
			}
			if err := Validate(tasks, tc.edges); err != nil {
				t.Fatal(err)
			}
			got := GraphWidth("g", tasks, tc.edges)
			if got != tc.want || got.Warn() != tc.warn {
				t.Fatalf("width = %+v, warn = %v; want %+v, %v", got, got.Warn(), tc.want, tc.warn)
			}
			text := fmt.Sprintf("width: tasks %d chain %d start %d review-deps %d", tc.want.Tasks, tc.want.Chain, tc.want.Start, tc.want.ReviewDeps)
			if got.String() != text {
				t.Fatalf("text = %q, want %q", got.String(), text)
			}
		})
	}
}

func checkGoalPriorityGroups(t *testing.T) {
	tasks := []Task{
		{GoalID: "base", ID: "root", Status: Paused, Touches: []string{"base/"}},
		{GoalID: "base", ID: "middle", Status: Blocked, BlockedReason: "needs_input: answer"},
		{GoalID: "high", ID: "last", Status: Pending},
		{GoalID: "low", ID: "last", Status: Pending},
		{GoalID: "low", ID: "done", Status: Done},
		{GoalID: "low", ID: "closed", Status: Blocked, BlockedReason: "closed: withdrawn"},
		{GoalID: "base", ID: "old", Status: Pending},
		{GoalID: "off", ID: "alone", Status: ReadyStatus},
	}
	edges := []Edge{
		{GoalID: "base", From: "root", To: "middle"},
		{GoalID: "high", FromGoal: "base", From: "middle", To: "last"},
		{GoalID: "low", FromGoal: "base", From: "middle", To: "last"},
		{GoalID: "low", From: "done", To: "last"},
		{GoalID: "low", From: "closed", To: "last"},
		{GoalID: "low", FromGoal: "base", From: "old", To: "done"},
		{GoalID: "low", FromGoal: "base", From: "old", To: "closed"},
	}
	ranks, groups := PriorityGroups(tasks, edges, map[string]int{"high": 1, "low": 2, "off": 0})
	wantRanks := map[string]int{"base/root": 1, "base/middle": 1, "high/last": 1, "low/last": 2}
	wantGroups := map[string][]TaskRef{
		"high": {{GoalID: "base", ID: "root", Touches: []string{"base/"}}, {GoalID: "base", ID: "middle"}, {GoalID: "high", ID: "last"}},
		"low":  {{GoalID: "base", ID: "root", Touches: []string{"base/"}}, {GoalID: "base", ID: "middle"}, {GoalID: "low", ID: "last"}},
	}
	if !reflect.DeepEqual(ranks, wantRanks) || !reflect.DeepEqual(groups, wantGroups) {
		t.Fatalf("ranks=%v groups=%+v", ranks, groups)
	}
	groups["high"][0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "base/" || groups["low"][0].Touches[0] != "base/" {
		t.Fatal("groups alias touches")
	}
}

func checkExecutionScopeInvalid(t *testing.T) {
	for _, test := range []struct {
		scope   string
		targets []string
	}{
		{"", nil}, {"project", []string{"g"}}, {"goal", []string{"g/a"}}, {"goal", []string{""}},
		{"task", []string{"g"}}, {"task", []string{"g/a/b"}}, {"task", []string{"g/"}},
		{"goal", nil}, {"task", nil}, {"goal", []string{"g", "h"}}, {"task", []string{"g/a", "g/b"}},
		{"tasks", nil}, {"tasks", []string{""}}, {"tasks", []string{"g"}},
		{"tasks", []string{"g/a/b"}}, {"tasks", []string{"G/a"}}, {"tasks", []string{"g/a", "g/a"}},
	} {
		tasks := []Task{
			{GoalID: "g", ID: "a", Status: ReadyStatus},
			{GoalID: "g", ID: "b", Status: ReadyStatus},
			{GoalID: "G", ID: "a", Status: ReadyStatus},
			{GoalID: "g", ID: "a/b", Status: ReadyStatus},
		}
		if _, err := ExecutionScope(tasks, nil, test.scope, test.targets, true); err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	if _, err := ExecutionScope(nil, nil, "goal", []string{"missing"}, true); !errors.Is(err, ErrExecutionTargetUnknown) {
		t.Fatalf("missing target: %v", err)
	}
	tasks := []Task{
		{GoalID: "g", ID: "ready", Status: ReadyStatus},
		{GoalID: "g", ID: "done", Status: Done},
		{GoalID: "g", ID: "closed", Status: Blocked, BlockedReason: "closed: withdrawn"},
	}
	for _, test := range []struct {
		target string
		want   error
	}{
		{"g/missing", ErrExecutionTargetUnknown},
		{"g/done", ErrExecutionTargetEnded},
		{"g/closed", ErrExecutionTargetEnded},
	} {
		for _, start := range []bool{false, true} {
			got, err := ExecutionScope(tasks, nil, "tasks", []string{"g/ready", test.target}, start)
			if !errors.Is(err, test.want) || len(got) != 0 {
				t.Fatalf("%s start=%v: got %+v, %v", test.target, start, got, err)
			}
		}
	}
}

func checkExecutionCandidates(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "ready", Status: ReadyStatus, Seq: 1},
		{GoalID: "g", ID: "paused", Status: Paused, Attempt: 2, Seq: 2},
		{GoalID: "g", ID: "blocked", Status: Blocked, BlockedReason: "needs_input: answer", Seq: 3},
		{GoalID: "g", ID: "pending", Status: Pending, Seq: 4},
		{GoalID: "g", ID: "running", Status: Running, Seq: 5},
		{GoalID: "g", ID: "done", Status: Done, Seq: 6},
		{GoalID: "g", ID: "unselected", Status: Paused, Seq: 7},
	}
	selected, err := ExecutionScope(tasks[:6], nil, "project", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	edges := []Edge{{GoalID: "g", From: "ready", To: "pending"}}
	got := ExecutionCandidates(tasks, edges, selected)
	want := []TaskRef{{GoalID: "g", ID: "ready"}, {GoalID: "g", ID: "paused"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates: %+v", got)
	}
	if tasks[1].Status != Paused || tasks[1].Attempt != 2 || tasks[2].BlockedReason != "needs_input: answer" {
		t.Fatal("candidate calculation changed lifecycle fields")
	}
	tasks[0].Status = Done
	got = ExecutionCandidates(tasks, edges, selected)
	want = []TaskRef{{GoalID: "g", ID: "paused"}, {GoalID: "g", ID: "pending"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after prerequisite: %+v", got)
	}
}

func checkWithGoalReviewSkipsReservedGoals(t *testing.T) {
	t.Parallel()
	for _, goal := range []string{"theora-compare-x", "theora-briefer", "ordinary"} {
		t.Run(goal, func(t *testing.T) {
			tasks := []Task{{GoalID: goal, ID: "a", Status: Pending, Touches: []string{"core/a"}}, {GoalID: goal, ID: "b", Status: Pending, Touches: []string{"core/b"}}}
			edges := []Edge{{GoalID: goal, From: "a", To: "b"}}
			before := append([]Task(nil), tasks...)
			got, links := WithGoalReview(tasks, edges, "Goal 전체 리뷰")
			if !reflect.DeepEqual(tasks, before) {
				t.Fatal("mutated input")
			}
			if goal != "ordinary" {
				if !reflect.DeepEqual(got, tasks) || !reflect.DeepEqual(links, edges) {
					t.Fatal(got, links)
				}
				return
			}
			if len(got) != 3 || got[2].ID != "goal-review" || got[2].GoalID != goal {
				t.Fatal(got)
			}
			want := append(append([]Edge(nil), edges...), Edge{GoalID: goal, From: "a", To: "goal-review"}, Edge{GoalID: goal, From: "b", To: "goal-review"})
			if !reflect.DeepEqual(links, want) {
				t.Fatal(links)
			}
		})
	}
}

func checkReadyOrderIsDeterministic(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Status: Pending}, {GoalID: "g", ID: "b", Status: ReadyStatus},
		{GoalID: "g", ID: "z", Status: Pending}, {GoalID: "g", ID: "d", Status: Done},
		{GoalID: "g", ID: "e", Status: Done}, {GoalID: "g", ID: "waiting", Status: Pending},
		{GoalID: "g", ID: "blocked", Status: Blocked}, {GoalID: "g", ID: "running", Status: Running},
		{GoalID: "h", ID: "z", Status: Pending},
	}
	edges := []Edge{{"g", "g", "d", "a"}, {"g", "g", "e", "a"}, {"g", "g", "d", "b"}, {"g", "g", "blocked", "waiting"}}
	want := []TaskRef{{GoalID: "g", ID: "z"}, {GoalID: "h", ID: "z"}, {GoalID: "g", ID: "b"}, {GoalID: "g", ID: "a"}}
	rng := rand.New(rand.NewSource(42))
	for range 50 {
		rng.Shuffle(len(tasks), func(i, j int) { tasks[i], tasks[j] = tasks[j], tasks[i] })
		rng.Shuffle(len(edges), func(i, j int) { edges[i], edges[j] = edges[j], edges[i] })
		if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v; want %+v", got, want)
		}
	}
}

func checkStartableExcludesOverlappingTouches(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		a, b                  []string
		want, prefix, covered bool
	}{
		{"prefix", []string{"core/"}, []string{"core/graph/a.go"}, true, true, true},
		{"normalized", []string{`CORE\Graph\`}, []string{"core/graph/a.go"}, true, true, true},
		{"dot", []string{"core/./graph/"}, []string{"core/graph/a.go"}, true, true, true},
		{"literal prefix", []string{"core/graph"}, []string{"core/graphics"}, false, true, true},
		{"separate", []string{"core/graph/"}, []string{"core/store/"}, false, false, false},
		{"all", nil, []string{"core/"}, true, true, false},
		{"root", []string{"."}, []string{"core/"}, true, true, true},
		{"file directory suffix", []string{"a/b.js"}, []string{"a/b.js.d/x.js"}, false, true, true},
		{"file extension suffix", []string{"a/b.js"}, []string{"a/b.jsx"}, false, true, true},
		{"same file", []string{"a/b.js"}, []string{"a/b.js"}, true, true, true},
		{"file descendant", []string{"a/b.js"}, []string{"a/b.js/x"}, true, true, true},
		{"directory without slash", []string{"a"}, []string{"a/x"}, true, true, true},
		{"same directory", []string{"core/"}, []string{"core"}, true, true, false},
		{"slash bounds authority", []string{"core/"}, []string{"corex/file.go"}, false, false, false},
		{"name group authority", []string{"a/foo_"}, []string{"a/foo_bar.go"}, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if TouchesOverlap(tc.a, tc.b) != tc.want || TouchesOverlap(tc.b, tc.a) != tc.want {
				t.Fatal("wrong overlap")
			}
			if PrefixesOverlap(tc.a, tc.b) != tc.prefix || PrefixesOverlap(tc.b, tc.a) != tc.prefix {
				t.Fatal("wrong name-prefix overlap")
			}
			if got := CoversPath(tc.a, tc.b[0]); got != tc.covered {
				t.Fatalf("CoversPath = %v, want %v", got, tc.covered)
			}
		})
	}
	ready := []TaskRef{{GoalID: "g", ID: "a", Touches: []string{"core/"}}, {GoalID: "g", ID: "b", Touches: []string{"docs/"}}, {GoalID: "g", ID: "c", Touches: []string{"docs/core/"}}, {GoalID: "g", ID: "all"}}
	running := []Task{{GoalID: "g", ID: "r", Touches: []string{`CORE\graph\`}}}
	if got := Startable(ready, running, nil); !reflect.DeepEqual(got, ready[1:2]) {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(ready[3:], nil, nil); !reflect.DeepEqual(got, ready[3:]) {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(ready, []Task{{ID: "all"}}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := Startable(append(ready[3:4:4], ready[:3]...), nil, nil); len(got) != 1 || got[0].ID != "all" {
		t.Fatalf("got %+v", got)
	}
}

func checkWithGoalReview(t *testing.T) {
	tasks := []Task{
		{GoalID: "g", ID: "a", Touches: []string{"./src/a/"}, Allowed: []string{"src/a/"}},
		{GoalID: "g", ID: "b", Touches: []string{"src/b/"}, Allowed: []string{"src/b/"}},
	}
	edges := []Edge{{GoalID: "g", From: "a", To: "b"}}
	out, links := WithGoalReview(tasks, edges, "Goal 전체 리뷰")
	if len(out) != 3 || len(links) != 3 || len(tasks) != 2 || len(edges) != 1 {
		t.Fatalf("input mutation or missing review: %+v %+v", out, links)
	}
	review := out[2]
	if review.ID != "goal-review" || review.Status != Pending || !reflect.DeepEqual(review.Touches, []string{"src/a/", "src/b/"}) || !reflect.DeepEqual(review.Allowed, review.Touches) {
		t.Fatalf("review: %+v", review)
	}
	if err := Validate(out, links); err != nil {
		t.Fatal(err)
	}
	again, againEdges := WithGoalReview(out, links, "Goal 전체 리뷰")
	if !reflect.DeepEqual(again, out) || !reflect.DeepEqual(againEdges, links) {
		t.Fatal("explicit review must be unchanged")
	}
	single, singleEdges := WithGoalReview(tasks[:1], nil, "Goal 전체 리뷰")
	if !reflect.DeepEqual(single, tasks[:1]) || len(singleEdges) != 0 {
		t.Fatal("single Task must not get a review")
	}
}

func checkReviewTouches(t *testing.T) {
	var exact []string
	for i := range 60 {
		exact = append(exact, fmt.Sprintf("exact/f%02d.go", i))
	}
	for _, tc := range []struct {
		name    string
		files   []string
		allowed []string
		want    []string
	}{
		{"outside allowed", []string{"a/x.go", "b/x.go"}, []string{"a/"}, []string{"a/x.go"}},
		{"sorted and unique", []string{"a/y.go", "a/x.go", "a/x.go"}, []string{"a/"}, []string{"a/x.go", "a/y.go"}},
		{"no files", nil, []string{"a/"}, nil},
		{"blank file", []string{"", "a/x.go"}, nil, []string{"a/x.go"}},
		{"all outside", []string{"b/x.go"}, []string{"a/"}, nil},
		{"prose allowed", []string{"a/x.go"}, nil, []string{"a/x.go"}},
		{"exactly the limit", exact[:50], exact, exact[:50]},
		{"exact files over the limit", exact, exact, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ReviewTouches(tc.files, tc.allowed)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v; want %+v", got, tc.want)
			}
			for _, value := range got {
				if len(tc.allowed) > 0 && !CoversPath(tc.allowed, value) {
					t.Fatalf("%q is outside the stored allowed paths", value)
				}
			}
		})
	}
}

func checkGoalStatus(t *testing.T) {
	for _, tc := range []struct {
		tasks []Task
		want  string
	}{
		{nil, "done"}, {[]Task{{Status: Done}}, "done"}, {[]Task{{Status: Done}, {Status: Blocked}}, "blocked"},
		{[]Task{{Status: Running}, {Status: Blocked}}, "blocked"}, {[]Task{{Status: Done}, {Status: Pending}}, "open"},
	} {
		if got := GoalStatus(tc.tasks); got != tc.want {
			t.Fatalf("got %s; want %s", got, tc.want)
		}
	}
}

func checkStartableIgnoresSharedPaths(t *testing.T) {
	ready := []TaskRef{
		{GoalID: "g", ID: "a", Touches: []string{"core/graph/", "docs/core/DESIGN.md"}},
		{GoalID: "g", ID: "b", Touches: []string{"core/engine/", "docs/core/DESIGN.md"}},
	}
	shared := []string{"docs/", "theora.budget.json"}
	if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready) {
		t.Fatal(got)
	}
	running := []Task{{GoalID: "g", ID: "a", Touches: ready[0].Touches}}
	if got := Startable(ready, running, shared); !reflect.DeepEqual(got, ready[1:]) {
		t.Fatal(got)
	}
	if got := Startable(ready, nil, nil); !reflect.DeepEqual(got, ready[:1]) {
		t.Fatal("without shared paths", got)
	}
	ready[1].Touches = []string{"CORE\\GRAPH\\spec.go", "docs/core/DESIGN.md"}
	if got := Startable(ready, nil, shared); !reflect.DeepEqual(got, ready[:1]) {
		t.Fatal("code overlap", got)
	}

	ready[1].Touches = []string{"."}
	if got := Startable(ready, nil, shared); len(got) != 1 {
		t.Fatal("broad declaration", got)
	}
	for _, tc := range []struct {
		name, shared, touch, other string
		want                       bool
	}{
		{"shared child", "core/shared/", "core/shared/x.go", "core/shared/x.go", false},
		{"private parent", "core/shared/", "core/", "core/private/x.go", true},
		{"shared name boundary", "core/shared", "core/sharedx/a.go", "core/sharedx/a.go", true},
		{"shared directory itself", "core/shared/", "core/shared", "core/shared/x.go", false},
		{"shared root", ".", "core/x.go", "core/x.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, shared := []string{tc.touch}, []string{tc.other}, []string{tc.shared}
			if TouchesBlock(a, b, shared) != tc.want || TouchesBlock(b, a, shared) != tc.want {
				t.Fatal("wrong shared-path blocking")
			}
		})
	}
}

func checkIsolatedTasksSkipTouchBlocking(t *testing.T) {
	t.Parallel()
	tasks := []Task{
		{GoalID: "theora-compare-x", ID: "p1-a", Status: Pending, Compare: `{"pair":1}`, Touches: []string{"core/"}},
		{GoalID: "theora-compare-x", ID: "p1-b", Status: ReadyStatus, Compare: `{"pair":1}`, Touches: []string{"core/"}},
		{GoalID: "ordinary", ID: "t", Status: ReadyStatus, Touches: []string{"core/"}},
	}
	ready := Ready(tasks, nil)
	want := []TaskRef{
		{GoalID: "theora-compare-x", ID: "p1-a", Touches: []string{"core/"}, Isolated: true, Pair: "theora-compare-x#1"},
		{GoalID: "theora-compare-x", ID: "p1-b", Touches: []string{"core/"}, Isolated: true, Pair: "theora-compare-x#1"},
		{GoalID: "ordinary", ID: "t", Touches: []string{"core/"}},
	}
	if !reflect.DeepEqual(ready, want) {
		t.Fatal("Ready metadata", ready)
	}
	ready[0].Touches[0] = "changed"
	if tasks[0].Touches[0] != "core/" {
		t.Fatal("Ready aliases input")
	}
	ready = Ready(tasks, nil)
	if got := Startable(ready, nil, nil); !reflect.DeepEqual(got, ready) {
		t.Fatal("isolated arms blocked each other", got)
	}
	for _, tc := range []struct {
		name    string
		waiting []TaskRef
		running []Task
		want    []TaskRef
	}{
		{"ordinary running", ready[:2], []Task{{GoalID: "normal", ID: "active", Status: Running, Touches: []string{"core/"}}}, ready[:2]},
		{"isolated running", ready[2:], []Task{{GoalID: tasks[0].GoalID, ID: tasks[0].ID, Compare: tasks[0].Compare, Status: Running, Touches: tasks[0].Touches}}, ready[2:]},
		{"same task running", ready[:2], []Task{{GoalID: tasks[0].GoalID, ID: tasks[0].ID, Compare: tasks[0].Compare, Status: Running, Touches: tasks[0].Touches}}, ready[1:2]},
		{"ordinary overlap", ready[2:], []Task{{GoalID: "normal", ID: "active", Status: Running, Touches: []string{"core/"}}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Startable(tc.waiting, tc.running, nil); !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got)
			}
		})
	}

	if got := TouchWaits(ready, ready, nil); len(got) != 0 {
		t.Fatal("isolated touch waits", got)
	}
	active := []TaskRef{{GoalID: "normal", ID: "active", Touches: []string{"core/"}}}
	if got := TouchWaits(ready, active, nil); !reflect.DeepEqual(got, map[string][]string{"ordinary/t": {"normal/active"}}) {
		t.Fatal(got)
	}

	if got := Startable([]TaskRef{{GoalID: "empty", ID: "e", Isolated: true}, ready[2]}, nil, nil); len(got) != 2 {
		t.Fatal(got)
	}
}

func checkGoalSpecAllowedCoversTouches(t *testing.T) {
	cases := []struct {
		name     string
		allowed  any
		touches  []string
		rule, at string
	}{
		{"empty", []string{}, []string{"any/path"}, "", ""},
		{"normalized", []string{`CORE\Graph\`, "docs/"}, []string{"core/./graph/spec.go", "docs/x"}, "", ""},
		{"literal prefix", []string{"core/graph"}, []string{"core/graphics/x"}, "", ""},
		{"outside", []string{"core/graph/"}, []string{"core/graph/a.go", "core/store/b.go"}, "touches_outside_allowed", "touches[1]"},
		{"reverse overlap", []string{"core/graph/spec.go"}, []string{"core/graph/"}, "touches_outside_allowed", "touches[0]"},
		{"absolute", []string{"/root"}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"parent", []string{`core\..\x`}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"empty path", []string{""}, []string{"a"}, "allowed_path", "allowed[0]"},
		{"null", nil, []string{"a"}, "json_type", "allowed"},
		{"type", "core/", []string{"a"}, "json_type", "allowed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"id": "g", "title": "goal", "spec": "spec", "tasks": []any{map[string]any{"id": "t", "title": "task", "spec": "spec", "touches": c.touches, "allowed": c.allowed}}})
			if err != nil {
				t.Fatal(err)
			}
			_, tasks, _, err := ParseGoalSpec(data)
			if c.rule == "" {
				if err != nil || !tasks[0].AllowedSet {
					t.Fatalf("tasks=%+v err=%v", tasks, err)
				}
				return
			}
			var se *SpecError
			if !errors.As(err, &se) || se.Rule != c.rule || se.Path != "$.tasks[0]."+c.at {
				t.Fatalf("error=%v", err)
			}
		})
	}
	for _, n := range []int{100, 101} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			allowed := make([]string, n)
			for i := range allowed {
				allowed[i] = "core/"
			}
			data, err := json.Marshal(map[string]any{"id": "g", "title": "goal", "spec": "s", "tasks": []any{map[string]any{"id": "t", "title": "task", "spec": "s", "touches": []string{"core/x"}, "allowed": allowed}}})
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, err = ParseGoalSpec(data)
			if n == 100 && err != nil {
				t.Fatal(err)
			}
			if n == 101 {
				var se *SpecError
				if !errors.As(err, &se) || se.Rule != "allowed_count" {
					t.Fatalf("error=%v", err)
				}
			}
		})
	}
}

func checkParseGoalSpecBriefValues(t *testing.T) {
	for _, value := range []string{"가", strings.Repeat("가", 400), "**굵게** `코드` [링크](https://example.invalid)"} {
		want := map[string]string{"why": value, "what": value, "how": value}
		_, tasks, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) { task["brief"] = want }))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(tasks[0].Brief), &got); err != nil {
			t.Fatal(err)
		}
		if !tasks[0].BriefSet || !reflect.DeepEqual(got, want) {
			t.Fatalf("brief = %+v", tasks[0])
		}
	}
	for _, set := range []bool{false, true} {
		_, tasks, _, err := ParseGoalSpec(specJSON(t, func(_, task map[string]any) {
			if set {
				task["brief"] = nil
			}
		}))
		if err != nil || tasks[0].BriefSet != set || tasks[0].Brief != "" {
			t.Fatalf("absent/null: %+v, %v", tasks, err)
		}
	}
}

func specJSON(t *testing.T, change func(map[string]any, map[string]any)) []byte {
	task := map[string]any{"id": "a", "title": "A", "spec": "task", "touches": []string{"core/"}}
	goal := map[string]any{"id": "g", "title": "G", "spec": "goal", "tasks": []any{task}}
	change(goal, task)
	data, err := json.Marshal(goal)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkParseGoalSpecRejectsEachRule(t *testing.T) {
	cases := []struct {
		name, rule, path string
		change           func(map[string]any, map[string]any)
	}{
		{"goal id", "id", "$.id", func(g, _ map[string]any) { g["id"] = "Bad" }},
		{"task id", "id", "$.tasks[0].id", func(_, a map[string]any) { a["id"] = strings.Repeat("a", 41) }},
		{"missing id", "id", "$.tasks[0].id", func(_, a map[string]any) { delete(a, "id") }},
		{"duplicate id", "duplicate_task", "$.tasks[1].id", func(g, a map[string]any) { g["tasks"] = []any{a, a} }},
		{"missing dep", "missing_dependency", "$.tasks[0].deps[0]", func(_, a map[string]any) { a["deps"] = []string{"absent"} }},
		{"self dep", "self_dependency", "$.tasks[0].deps[0]", func(_, a map[string]any) { a["deps"] = []string{"a"} }},
		{"duplicate dep", "duplicate_edge", "$.tasks[1].deps[1]", func(g, a map[string]any) {
			g["tasks"] = []any{a, map[string]any{"id": "b", "title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"a", "a"}}}
		}},
		{"cycle", "cycle", "$.tasks", func(g, a map[string]any) {
			a["deps"] = []string{"c"}
			g["tasks"] = []any{a, map[string]any{"id": "b", "title": "B", "spec": "b", "touches": []string{"core/"}, "deps": []string{"a"}}, map[string]any{"id": "c", "title": "C", "spec": "c", "touches": []string{"core/"}, "deps": []string{"b"}}}
		}},
		{"empty title", "title", "$.title", func(g, _ map[string]any) { g["title"] = "" }},
		{"long title", "title", "$.tasks[0].title", func(_, a map[string]any) { a["title"] = strings.Repeat("가", 201) }},
		{"empty spec", "spec", "$.tasks[0].spec", func(_, a map[string]any) { a["spec"] = "" }},
		{"large spec", "spec", "$.spec", func(g, _ map[string]any) { g["spec"] = strings.Repeat("a", 65537) }},
		{"unknown goal key", "unknown_key", "$.extra", func(g, _ map[string]any) { g["extra"] = 1 }},
		{"unknown task key", "unknown_key", "$.tasks[0].extra", func(_, a map[string]any) { a["extra"] = 1 }},
		{"absolute", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{"/tmp"} }},
		{"drive", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`C:\tmp`} }},
		{"drive relative", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`C:tmp`} }},
		{"unc", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`\\server\share`} }},
		{"parent", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{`core\..\other`} }},
		{"empty path", "touches_path", "$.tasks[0].touches[0]", func(_, a map[string]any) { a["touches"] = []string{""} }},
		{"51 paths", "touches_count", "$.tasks[0].touches", func(_, a map[string]any) { a["touches"] = strings.Fields(strings.Repeat("core/ ", 51)) }},
		{"wrong type", "json_type", "$.tasks[0].deps", func(_, a map[string]any) { a["deps"] = 1 }},
		{"null text", "json_type", "$.title", func(g, _ map[string]any) { g["title"] = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, tasks, edges, err := ParseGoalSpec(specJSON(t, tc.change))
			var se *SpecError
			if !errors.As(err, &se) {
				t.Fatalf("want SpecError, got %v", err)
			}
			if se.Rule != tc.rule || se.Path != tc.path {
				t.Fatalf("got %+v; want %s at %s", se, tc.rule, tc.path)
			}
			if !reflect.DeepEqual(g, Goal{}) || tasks != nil || edges != nil {
				t.Fatal("error returned partial graph")
			}
		})
	}
}
