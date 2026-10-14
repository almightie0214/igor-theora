package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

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

func TestGateAbsentSkipsGateRun(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "fast-forward", true: "merged-tree"}[moved], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			removeFixtureGate(t, f)
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				packet := req.Items[0].Text
				requireText(t, packet, "Gate commands:\n(없음: theora.gate.json이 base에 없다)",
					"Gate results:\ntheora.gate.json 없음: 이 저장소에는 검사 명령이 없다. 검사 결과 없이 diff만으로 판정한다.")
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
		})
	}
}

func TestGateAddedByTaskAppliesNext(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"theora.gate.json"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	removeFixtureGate(t, f)
	definition := gateFile(childArgs("pass"))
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

func TestGateDeletedByTaskStillApplies(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"theora.gate.json"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("delete_file", map[string]any{"path": "theora.gate.json"}), toolCall("submit", map[string]any{"summary": "Remove gate", "tests_run": []string{}})), nil
	})
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("deleting the definition weakened its own attempt: %+v", gates)
	}
	if len(runsAt(f.runs("t2"), "gate")) != 0 {
		t.Fatal("deleted definition applied to the next task")
	}
	assertAbsentResult(t, runsAt(f.runs("t2"), "capture")[0])
	assertAbsentResult(t, runsAt(f.runs("t2"), "merge")[0])
}

func TestAbsentCandidateUsesMergedHeadGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	removeFixtureGate(t, f)
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"theora.gate.json": gateFile(childArgs("pass"))}))
		return passReview(), nil
	})
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || !integrationGate(gates[0]) || gates[0].Status != "succeeded" {
		t.Fatalf("new main gate not applied to merged tree: %+v", gates)
	}
	assertAbsentResult(t, runsAt(f.runs("t1"), "capture")[0])
	if strings.Contains(runsAt(f.runs("t1"), "merge")[0].Result, `"gate":"absent"`) {
		t.Fatal("merge inherited candidate absence instead of inspecting main")
	}
}

func TestGateEmptyCommandsStillRejected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.gate.json": `{"commands":[]}`})
	f.moveMain(f.base)
	f.deps.Limits.MaxAttempts, f.deps.Limits.MaxFixRounds = 1, 1
	f.e = New(f.deps)
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed || !strings.Contains(gates[0].Result, "gate.commands must contain at least one command") {
		t.Fatalf("empty definition did not fail gate: %+v", gates)
	}
	if f.provider.count("t1/reviewer") != 0 || len(runsAt(f.runs("t1"), "merge")) != 0 {
		t.Fatal("invalid gate reached review or merge")
	}
}

func TestRestartAcceptsReviewAfterCaptureWithoutGate(t *testing.T) {
	t.Parallel()
	for _, marked := range []bool{false, true} {
		t.Run(map[bool]string{false: "unmarked", true: "absent"}[marked], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			removeFixtureGate(t, f)
			a := seedSubmittedAttempt(t, f)
			capture := f.e.capture
			if marked {
				capture = f.e.captureForRound
			}
			if err := f.e.stage(f.ctx, a, "capture", func() error { return capture(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			startStageRow(t, f, a, "review")
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			next := f.e.continued[taskKey{"g1", "t1"}]
			if !marked {
				if next != nil || f.task("t1").Status != graph.ReadyStatus || !strings.Contains(f.log.String(), "run order mismatch") {
					t.Fatalf("unmarked capture accepted: %+v %s", next, f.log.String())
				}
				return
			}
			if next == nil || next.entry != "review" || next.round != 1 || f.task("t1").Attempt != 1 {
				t.Fatalf("review not continued: %+v %s", next, f.log.String())
			}
			f.done()
			runs := f.runs("t1")
			checkRoundStages(t, f, "prepare1 implement1 capture1 review1 review1 merge1")
			assertAbsentResult(t, runsAt(runs, "merge")[0])
		})
	}
}

func TestMergeGateAbsenceResults(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"present", "absent", "read-error", "published", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			if mode != "present" {
				removeFixtureGate(t, f)
			}
			a := seedSubmittedAttempt(t, f)
			if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			if mode == "published" {
				f.moveMain(a.candidate)
				a.validated = []mergeValidated{{Head: a.base, Commit: a.candidate}}
				// The first fetch fails before the normal head inspection; the
				// deferred publication check must supply the absence marker.
				f.failNext("Fetch", errors.New("transient fetch failure"))
			} else if mode == "unchanged" {
				a.candidate = a.base
			}
			cause := errors.New("file read failed")
			if mode == "read-error" {
				f.failNext("FileAt", cause)
			}
			err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.mergeLocked(f.ctx, a) })
			if mode == "read-error" {
				if !errors.Is(err, cause) || len(f.calls("PushCommit")) != 0 || a.result.(*mergeResult).Gate != "" {
					t.Fatalf("read error ignored: %v %+v", err, a.result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			run := runsAt(f.runs("t1"), "merge")[0]
			if mode == "present" {
				if strings.Contains(run.Result, `"gate":"absent"`) {
					t.Fatal("present gate recorded as absent")
				}
			} else {
				assertAbsentResult(t, run)
			}
			if len(runsAt(f.runs("t1"), "gate")) != 0 || len(f.calls("PrepareIntegration")) != 0 {
				t.Fatal("test did not exercise the direct merge path")
			}
		})
	}
}

func TestDeferredPublicationGateReadError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	removeFixtureGate(t, f)
	a := seedSubmittedAttempt(t, f)
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	f.moveMain(a.candidate)
	a.validated = []mergeValidated{{Head: a.base, Commit: a.candidate}}
	cause := errors.New("publication gate read failed")
	f.failNext("Fetch", errors.New("transient fetch failure"))
	f.failNext("FileAt", cause)
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.mergeLocked(f.ctx, a) })
	if !errors.Is(err, cause) {
		t.Fatalf("publication read error lost: %v", err)
	}
	// stage leaves failures open for its caller to record the interruption.
	if closeErr := f.e.closeStage(f.ctx, a, err, ""); closeErr != nil {
		t.Fatal(closeErr)
	}
	run := runsAt(f.runs("t1"), "merge")[0]
	if run.Status != "interrupted" || run.Failure != graph.Interrupted || !strings.Contains(run.Result, `"publication_unknown":true`) {
		t.Fatalf("publication error not recorded: %+v", run)
	}
	result := a.result.(*mergeResult)
	if !result.PublicationUnknown || result.Gate != "" || len(f.calls("PushCommit")) != 0 {
		t.Fatalf("read error completed publication: %+v", result)
	}
}

type gateReadGit struct {
	Git
	err error
}

func (g gateReadGit) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if name == "theora.gate.json" {
		return nil, g.err
	}
	return g.Git.FileAt(ctx, commit, name)
}

func TestGateAbsenceReadErrors(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"capture", "gate", "merged-gate"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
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
				err = f.e.mergedGate(f.ctx, a, a.worktree, a.base, a.candidate, &rerun, nil)
			}
			if !errors.Is(err, cause) || len(runsAt(f.runs("t1"), "gate")) != 0 {
				t.Fatalf("read failure became absence: %v", err)
			}
		})
	}
}
