package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestInternalErrorRecordsCause(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, patch, text, want string
		cause                   error
		kind                    graph.Failure
	}{
		{name: "boom", text: "boom", want: "boom", kind: graph.InternalError},
		{name: "salvage", patch: "saved.patch", text: "boom", want: "boom", kind: graph.InternalError},
		{name: "ascii", text: strings.Repeat("a", 2500), want: strings.Repeat("a", 2000), kind: graph.InternalError},
		{name: "hangul", text: strings.Repeat("한", 2500), want: strings.Repeat("한", 2000), kind: graph.InternalError},
		{name: "empty", patch: "saved.patch", cause: gitops.ErrNothingToCommit, kind: graph.EmptyCandidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "capture", StartedAt: f.clock.Now()})
			if err != nil {
				t.Fatal(err)
			}
			cause := tc.cause
			if cause == nil {
				cause = errors.New(tc.text)
			}
			a := &attemptState{task: f.task("t1"), runID: id, stage: "capture"}
			if tc.patch != "" {
				a.result = map[string]any{"candidate_commit": f.base, "count": int64(9007199254740993)}
			}
			if err := f.e.closeStage(f.ctx, a, cause, tc.patch); err != nil {
				t.Fatal(err)
			}
			runs := f.runs("t1")
			if len(runs) != 1 || runs[0].ID != id || runs[0].Status != "failed" || runs[0].Failure != tc.kind {
				t.Fatalf("closed run: %+v", runs)
			}
			checkStageFailureResult(t, runs[0], tc.want, tc.patch, f.base)
			checkStageFailureLog(t, f.log.String(), id, tc.kind, cause.Error())
		})
	}
}

func checkStageFailureResult(t *testing.T, run store.Run, want, patch, base string) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(run.Result), &data); err != nil {
		t.Fatal(err)
	}
	var recorded string
	if run.Failure == graph.InternalError {
		if err := json.Unmarshal(data["error"], &recorded); err != nil {
			t.Fatal(err)
		}
		if recorded != want || !utf8.ValidString(recorded) || utf8.RuneCountInString(recorded) != utf8.RuneCountInString(want) {
			t.Fatalf("error = %q, want %q", recorded, want)
		}
	} else if _, exists := data["error"]; exists {
		t.Fatalf("non-internal failure has error: %s", run.Result)
	}
	if patch != "" {
		if string(data["salvage_patch"]) != `"saved.patch"` || string(data["candidate_commit"]) != `"`+base+`"` || string(data["count"]) != "9007199254740993" {
			t.Fatalf("original fields lost: %s", run.Result)
		}
	}
}

func checkStageFailureLog(t *testing.T, logs string, id int64, kind graph.Failure, cause string) {
	found := 0
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		if line == "" {
			continue
		}
		var entry struct {
			Level, Msg, Task, Stage, Failure, Error string
			Run                                     int64
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Msg != "stage failed" {
			continue
		}
		found++
		if entry.Level != "WARN" || entry.Task != "g1/t1" || entry.Stage != "capture" || entry.Run != id || entry.Failure != string(kind) || entry.Error != cause {
			t.Fatalf("unexpected stage warning: %s", line)
		}
	}
	want := 0
	if kind == graph.InternalError {
		want = 1
	}
	if found != want {
		t.Fatalf("stage warnings = %d, want %d; logs=%s", found, want, logs)
	}
}

func TestGoalReviewInternalErrorRecordsCause(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cause error
		kind  graph.Failure
		want  string
	}{
		{"internal", errors.New("boom"), graph.InternalError, "internal_error: boom"},
		{"ascii", errors.New(strings.Repeat("a", 2500)), graph.InternalError, "internal_error: " + strings.Repeat("a", 1984)},
		{"hangul", errors.New(strings.Repeat("한", 2500)), graph.InternalError, "internal_error: " + strings.Repeat("한", 1984)},
		{"unavailable", codex.ErrProviderUnavailable, graph.ProviderUnavailable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, twoReviewTasks(), nil)
			f.provider.set("goal-review/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				return codex.Response{}, tc.cause
			})
			f.until(func() bool {
				runs := f.runs("goal-review")
				return len(runs) > 0 && runs[0].Status != "running"
			})
			run := f.runs("goal-review")[0]
			if run.Stage != "goal_review" || run.Status != "failed" || run.Failure != tc.kind {
				t.Fatalf("goal review: %+v; logs=%s", run, f.log.String())
			}
			if tc.want == "" {
				if run.Result != "" {
					t.Fatalf("non-internal goal review result: %s", run.Result)
				}
				return
			}
			var data map[string]string
			if err := json.Unmarshal([]byte(run.Result), &data); err != nil {
				t.Fatal(err)
			}
			if len(data) != 1 || data["error"] != tc.want {
				t.Fatalf("goal review error: %s", run.Result)
			}
		})
	}
}
