package release

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newLandGateStore(t *testing.T) (*Runner, store.Run) {
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g", Spec: "g"}, []graph.Task{{GoalID: "g", ID: "t", Title: "t", Spec: "t", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	prior := store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: 1, Stage: "land", Worktree: "land", CandidateCommit: "head", StartedAt: testClock{}.Now()}
	prior.ID, err = s.StartRun(ctx, prior)
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: s}, prior
}

func writeLandGate(t *testing.T, rn *Runner, run store.Run, status, result string) int64 {
	run.ID = 0
	id, err := rn.Store.StartRun(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	var failure graph.Failure
	if status == "failed" {
		failure = graph.GateFailed
	}
	if err := rn.Store.FinishRun(context.Background(), id, status, failure, result, store.Usage{}, testClock{}.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestValidatedGateReadsStoredEvidence(t *testing.T) {
	t.Parallel()
	rn, prior := newLandGateStore(t)
	run := prior
	run.Stage = "gate"
	// A retry in the same land run must use its most recent matching gate.
	writeLandGate(t, rn, run, "succeeded", `{"passed":true,"output":"old","commands":[{"argv":["old"],"exit_code":0}]}`)
	writeLandGate(t, rn, run, "succeeded", `{"passed":true,"output":"gate stdout and stderr","commands":[{"argv":["go","version"],"exit_code":0},{"argv":["go","env","GOVERSION"],"exit_code":0}]}`)
	other := run
	other.Round++
	last := writeLandGate(t, rn, other, "succeeded", `{"passed":true,"output":"unrelated"}`)
	report, output, err := rn.validatedGate(context.Background(), prior, last+1, "head")
	if err != nil || !report.Passed || output != "gate stdout and stderr" || len(report.Commands) != 2 {
		t.Fatal("stored gate evidence not restored", report, output, err)
	}
	for i, argv := range [][]string{{"go", "version"}, {"go", "env", "GOVERSION"}} {
		if !reflect.DeepEqual(report.Commands[i].Argv, argv) || report.Commands[i].ExitCode != 0 {
			t.Fatal("command evidence changed", report.Commands)
		}
	}
}

func TestValidatedGateRejectsMissingOrInvalidEvidence(t *testing.T) {
	t.Parallel()
	valid := `{"passed":true,"output":"gate output","commands":[{"argv":["go","version"],"exit_code":0}]}`
	for _, tc := range []struct {
		name   string
		change func(*store.Run)
		status string
		result string
	}{
		{"missing", func(r *store.Run) { r.Stage = "review" }, "succeeded", valid},
		{"wrong head", func(r *store.Run) { r.CandidateCommit = "other" }, "succeeded", valid},
		{"wrong round", func(r *store.Run) { r.Round++ }, "succeeded", valid},
		{"wrong attempt", func(r *store.Run) { r.Attempt++ }, "succeeded", valid},
		{"wrong tree", func(r *store.Run) { r.Worktree = "task" }, "succeeded", valid},
		{"failed run", nil, "failed", valid},
		{"failed gate", nil, "succeeded", `{"passed":false}`},
		{"failed command", nil, "succeeded", `{"passed":true,"commands":[{"argv":["go","version"],"exit_code":1}]}`},
		{"invalid JSON", nil, "succeeded", `{"passed":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rn, prior := newLandGateStore(t)
			run := prior
			run.Stage = "gate"
			if tc.change != nil {
				tc.change(&run)
			}
			id := writeLandGate(t, rn, run, tc.status, tc.result)
			if report, _, err := rn.validatedGate(context.Background(), prior, id+1, "head"); err == nil || report.Passed {
				t.Fatal("accepted invalid gate evidence", report, err)
			}
		})
	}
}

func TestValidatedLandingRequiresExactGoalHead(t *testing.T) {
	t.Parallel()
	pass := "pass"
	r := Run{Task: graph.Task{GoalID: "g"}, Candidate: "head", Result: &Result{PR: 7}}
	valid := Result{Goal: "g", PR: 7, Head: "head", Gate: "pass", Verdict: &pass}
	if !validatedFor(&valid, &r, r.Candidate) || validatedFor(nil, &r, r.Candidate) {
		t.Fatal("validated head identity")
	}
	for _, change := range []func(*Result){
		func(v *Result) { v.Head = "other" },
		func(v *Result) { v.Goal = "other" },
		func(v *Result) { v.PR = 8 },
		func(v *Result) { v.Gate = "fail" },
		func(v *Result) { v.Verdict = nil },
		func(v *Result) { v.Needs = "fix" },
		func(v *Result) { verdict := "changes_requested"; v.Verdict = &verdict },
		func(v *Result) { v.Findings = []agent.Finding{{Severity: "blocking"}} },
	} {
		value := valid
		change(&value)
		if validatedFor(&value, &r, r.Candidate) {
			t.Fatal("accepted unrelated or unvalidated landing", value)
		}
	}
}
