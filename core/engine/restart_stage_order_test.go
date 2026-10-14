package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCaptureWithoutGateOrder(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, result, stage, status string
		round                       int
		accepted                    bool
	}{
		{"absent-first", `{"gate":"absent"}`, "review", "succeeded", 1, true},
		{"absent-fix", `{"gate":"absent"}`, "review", "succeeded", 2, true},
		{"unmarked-first", `{}`, "review", "succeeded", 1, false},
		{"unmarked-fix", `{}`, "review", "succeeded", 2, false},
		{"wrong-marker", `{"gate":"passed"}`, "review", "succeeded", 1, false},
		{"bad-result", `{"gate":true}`, "review", "succeeded", 1, false},
		{"failed-capture", `{"gate":"absent"}`, "review", "failed", 1, false},
		{"merge-still-requires-review", `{"gate":"absent"}`, "merge", "succeeded", 2, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			runs := []store.Run{
				{ID: 1, Stage: "capture", Round: test.round, Status: test.status, Result: test.result},
				{ID: 2, Stage: test.stage, Round: test.round, Status: "running"},
			}
			accepted := validAttemptStep(runs[0], runs[1]) && checkRunLink(runs, 1) == nil
			if accepted != test.accepted {
				t.Fatalf("accepted=%t want=%t: %+v", accepted, test.accepted, runs)
			}
		})
	}
	// Existing unchanged review fixes require prior succeeded gate evidence,
	// not the new absence marker, and must remain accepted.
	runs := []store.Run{
		{ID: 1, Stage: "prepare", Round: 1, Status: "succeeded"},
		{ID: 2, Stage: "implement", Round: 1, Status: "succeeded"},
		{ID: 3, Stage: "capture", Round: 1, Status: "succeeded", CandidateCommit: "c"},
		{ID: 4, Stage: "gate", Round: 1, Status: "succeeded", CandidateCommit: "c"},
		{ID: 5, Stage: "review", Round: 1, Status: "failed", Failure: graph.ReviewRejected},
		{ID: 6, Stage: "implement", Round: 2, Status: "succeeded"},
		{ID: 7, Stage: "capture", Round: 2, Status: "succeeded", CandidateCommit: "c", Result: `{"candidate_commit":"c","unchanged":true}`},
		{ID: 8, Stage: "review", Round: 2, Status: "running"},
	}
	if err := checkImplementOrder(runs); err != nil {
		t.Fatalf("unchanged review fix rejected: %v", err)
	}
}

func TestRestartStageMaterialMismatchResets(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"missing candidate", "nested gate without merge", "worktree", "base"} {
		t.Run(cause, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := seedSubmittedAttempt(t, f)
			if cause != "missing candidate" {
				if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
					t.Fatal(err)
				}
			}
			switch cause {
			case "nested gate without merge":
				a.worktree = filepath.Join(f.dir, ".theora", "worktrees", "integration")
			case "worktree":
				a.worktree = filepath.Join(f.dir, "wrong")
			case "base":
				a.base = a.candidate
			}
			startStageRow(t, f, a, "gate")
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 1 {
				t.Fatalf("invalid material continued: %+v", task)
			}
			if len(f.e.continued) != 0 || !strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatal("missing task-only reset warning")
			}
		})
	}
}
