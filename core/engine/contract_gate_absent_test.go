package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseGateAbsentSkipsGateRun(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "fast-forward", true: "merged-tree"}[moved], parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			removeFixtureGate(t, f)
			f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				packet := req.Items[0].Text
				requireText(t, packet, "Gate commands:\n(없음: theora.gate.json이 base에 없다)", "Candidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)")
				if strings.Contains(packet, "Gate results:") {
					t.Fatalf("reviewer packet carries gate results: %s", packet)
				}
				captures := runsAt(f.runs("T-1"), "capture")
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
			runs := f.runs("T-1")
			if len(runsAt(runs, "gate")) != 0 || len(runsAt(runs, "review")) != 1 {
				t.Fatalf("unexpected stage rows: %+v", runs)
			}
			merges := runsAt(runs, "merge")
			if len(merges) != 1 || merges[0].Status != "succeeded" || f.task("T-1").Status != graph.Done {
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

	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"theora.gate.json"}}, {ID: "T-2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "T-1", To: "T-2"}})
	removeFixtureGate(t, f)
	definition := gateFile(gateArgs("pass"))
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("theora.gate.json", definition), nil
	})
	f.done()
	if len(runsAt(f.runs("T-1"), "gate")) != 0 {
		t.Fatal("new definition applied to its own attempt")
	}
	assertAbsentResult(t, runsAt(f.runs("T-1"), "merge")[0])
	gates := runsAt(f.runs("T-2"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" || gates[0].BaseCommit != f.task("T-1").MergedCommit {
		t.Fatalf("next task did not use merged definition: %+v", gates)
	}
	if strings.Contains(runsAt(f.runs("T-2"), "merge")[0].Result, `"gate":"absent"`) {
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
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	cause := f.e.roundStages(f.ctx, a)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	// The invalid definition fails the gate that runs after review, and the Task never reaches merge.
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed || !strings.Contains(gates[0].Result, "gate.commands must contain at least one command") {
		t.Fatalf("empty definition did not fail gate: %+v", gates)
	}
	if f.provider.count("T-1/reviewer") != 1 || len(runsAt(f.runs("T-1"), "merge")) != 0 {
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
	for _, stage := range []string{"capture", "gate", "merged-gate"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			a := seedSubmittedAttempt(t, f)
			cause := errors.New("cannot read gate")
			f.e.deps.Git = gateReadGit{Git: f.git, err: cause}
			var err error
			switch stage {
			case "capture":
				err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) })
			case "gate":
				err = f.e.roundGate(f.ctx, a)
			case "merged-gate":
				a.result = &mergeResult{}
				rerun := false
				err = f.e.mergedGate(f.ctx, a, a.worktree, a.base, a.candidate, &rerun)
			}
			if !errors.Is(err, cause) || len(runsAt(f.runs("T-1"), "gate")) != 0 {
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

type gateOptionsRecorder struct {
	opts []gate.Options
}

func (*gateOptionsRecorder) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *gateOptionsRecorder) Run(_ context.Context, _ string, _ [][]string, opts gate.Options) (gate.Report, error) {
	g.opts = append(g.opts, opts)
	return gate.Report{Passed: true}, nil
}

func caseGateIdleTimeoutAndClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseGateIdleTimeoutAndClock)
}

func bubblecaseGateIdleTimeoutAndClock(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	recorder := &gateOptionsRecorder{}
	f.deps.Gate = recorder
	f.deps.RunIdleTimeout = 17 * time.Minute
	f.e = New(f.deps)
	f.done()
	if len(recorder.opts) != 1 {
		t.Fatalf("gate runs = %d, want 1", len(recorder.opts))
	}
	got := recorder.opts[0]
	if got.IdleTimeout != 17*time.Minute {
		t.Fatalf("gate IdleTimeout = %v, want 17m", got.IdleTimeout)
	}
	if got.Clock == nil || got.Clock != f.clock {
		t.Fatalf("gate Clock = %v, want fixture clock", got.Clock)
	}
}
