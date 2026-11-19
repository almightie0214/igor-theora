package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func caseGateAbsentSkipsGateRun(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "fast-forward", true: "merged-tree"}[moved], parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			removeFixtureGate(t, f)
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				packet := req.Items[0].Text
				requireText(t, packet, "Gate commands:\n(없음: theora.gate.json이 base에 없다)", "Candidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)")
				if strings.Contains(packet, "Gate results:") {
					t.Fatalf("reviewer packet carries gate results: %s", packet)
				}
				captures := runsAt(f.runs("t1"), "capture")
				if len(captures) != 1 || captures[0].Status != "succeeded" {
					return codex.Response{}, errors.New("capture not durable before review")
				}
				assertAbsentResult(t, captures[0])
				if moved {
					f.moveMain(f.commit(map[string]string{"upstream.txt": "new main\n"}))
				}
				return passReview(), nil
			})
			f.done()
			runs := f.runs("t1")
			if len(runsAt(runs, "gate")) != 0 || len(runsAt(runs, "review")) != 1 {
				t.Fatalf("unexpected stage rows: %+v", runs)
			}
			merges := runsAt(runs, "merge")
			if len(merges) != 1 || merges[0].Status != "succeeded" || f.task("t1").Status != graph.Done {
				t.Fatalf("not merged: %+v", runs)
			}
			assertAbsentResult(t, merges[0])
			if moved && len(f.calls("PrepareIntegration")) == 0 {
				t.Fatal("test did not exercise merged-tree gate boundary")
			}
		}))
	}
}

func caseGateAddedByTaskAppliesNext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGateAddedByTaskAppliesNext)
}

func bubblecaseGateAddedByTaskAppliesNext(t *testing.T) {

	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"theora.gate.json"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	removeFixtureGate(t, f)
	definition := gateFile(gateArgs("pass"))
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("theora.gate.json", definition), nil
	})
	f.done()
	if len(runsAt(f.runs("t1"), "gate")) != 0 {
		t.Fatal("new definition applied to its own attempt")
	}
	assertAbsentResult(t, runsAt(f.runs("t1"), "merge")[0])
	gates := runsAt(f.runs("t2"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" || gates[0].BaseCommit != f.task("t1").MergedCommit {
		t.Fatalf("next task did not use merged definition: %+v", gates)
	}
	if strings.Contains(runsAt(f.runs("t2"), "merge")[0].Result, `"gate":"absent"`) {
		t.Fatal("present gate recorded as absent")
	}
}

func caseGateEmptyCommandsStillRejected(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGateEmptyCommandsStillRejected)
}

func bubblecaseGateEmptyCommandsStillRejected(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.gate.json": `{"commands":[]}`})
	f.moveMain(f.base)
	f.e = New(f.deps)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	cause := f.e.roundStages(f.ctx, a)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	// The invalid definition fails the gate that runs after review, and the Task never reaches merge.
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed || !strings.Contains(gates[0].Result, "gate.commands must contain at least one command") {
		t.Fatalf("empty definition did not fail gate: %+v", gates)
	}
	if f.provider.count("t1/reviewer") != 1 || len(runsAt(f.runs("t1"), "merge")) != 0 {
		t.Fatal("invalid gate reached merge without its review")
	}
}

func (g gateReadGit) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if name == "theora.gate.json" {
		return nil, g.err
	}
	return g.Git.FileAt(ctx, commit, name)
}

func caseGateAbsenceReadErrors(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"capture", "checks", "gate", "merged-gate"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			a := seedSubmittedAttempt(t, f)
			cause := errors.New("cannot read gate")
			f.e.deps.Git = gateReadGit{Git: f.git, err: cause}
			var err error
			switch stage {
			case "capture":
				err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) })
			case "checks":
				err = f.e.stage(f.ctx, a, "review", func() error { return f.e.reviewRound(f.ctx, a) })
			case "gate":
				err = f.e.roundGate(f.ctx, a)
			case "merged-gate":
				a.result = &mergeResult{}
				rerun := false
				err = f.e.mergedGate(f.ctx, a, a.worktree, a.base, a.candidate, &rerun)
			}
			if !errors.Is(err, cause) || len(runsAt(f.runs("t1"), "gate")) != 0 {
				t.Fatalf("read failure became absence: %v", err)
			}
		}))
	}
}

func removeFixtureGate(t *testing.T, f *fixture) {
	if err := os.Remove(filepath.Join(f.dir, "theora.gate.json")); err != nil {
		t.Fatal(err)
	}
	f.base = f.commit(nil)
	f.moveMain(f.base)
}

func assertAbsentResult(t *testing.T, run store.Run) {
	var result struct {
		Gate string `json:"gate"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.Gate != "absent" {
		t.Errorf("missing gate absence in %s run: %+v (%v)", run.Stage, run, err)
	}
}

type gateReadGit struct {
	Git
	err error
}
