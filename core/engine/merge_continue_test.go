package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newMergedFix(t *testing.T) (*fixture, *mergedCheck) {
	f, g := newMergedCheck(t, goPackageFailure("--- FAIL: TestChanged\nFAIL\texample.org/project/changed\t0.100s\n", ""), "changed/file.go")
	return mergedFixFixture(t, f, g)
}

func newGitMergedFix(t *testing.T) (*fixture, *mergedCheck) {
	f, g := newGitMergedCheck(t, goPackageFailure("--- FAIL: TestChanged\nFAIL\texample.org/project/changed\t0.100s\n", ""), "changed/file.go")
	return mergedFixFixture(t, f, g)
}

func mergedFixFrom(t *testing.T, makeFixture fixtureMaker) (*fixture, *mergedCheck) {
	f, g := mergedCheckFixture(t, makeFixture(t, oneTask(), nil), goPackageFailure("--- FAIL: TestChanged\nFAIL\texample.org/project/changed\t0.100s\n", ""), "changed/file.go")
	return mergedFixFixture(t, f, g)
}

func mergedFixFixture(t *testing.T, f *fixture, g *mergedCheck) (*fixture, *mergedCheck) {
	f.e.deps.Limits.MaxFixRounds = 2
	f.deps = f.e.deps
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("external.txt", "new head\n")
			f.commit(nil)
			f.moveMain("HEAD")
		} else {
			merge, next := mergedFixRecord(t, f)
			requireText(t, req.Items[0].Text, "base_commit: "+next.Base, "Diff: "+next.Base+".."+next.Candidate)
			if packetValue(req.Items[0].Text, "base_commit: ") == merge.BaseCommit {
				t.Error("review used old packet base")
			}
		}
		return passReview(), nil
	})
	return f, g
}

func mergedFixRecord(t *testing.T, f *fixture) (store.Run, *mergedNext) {
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) == 0 {
		t.Fatal("missing merge")
	}
	next := mergeContinue(merges[0])
	if next == nil {
		t.Fatalf("merge missing continue: %+v", merges[0])
	}
	return merges[0], next
}

func submitMergedFix() codex.Response {
	return response(toolCall("submit", map[string]any{"summary": "TestChanged is unrelated to candidate behavior; retry unchanged", "tests_run": []string{"fixture"}, "dispositions": []any{}}))
}

func checkMergedRequest(t *testing.T, f *fixture, req codex.Request, fresh bool) {
	merge, next := mergedFixRecord(t, f)
	if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.Running {
		t.Errorf("task changed: %+v", task)
	}
	if f.treeHead(merge.Worktree) != next.Candidate {
		t.Error("implement did not move to merged tree")
	}
	text := req.Items[len(req.Items)-1].Text
	if fresh {
		requireText(t, text, "# Round 2", "# Merged tree", merge.BaseCommit[:12], next.Base[:12], next.Candidate[:12], "base_commit`은 `"+next.Base, "# Gate output", "TestChanged")
		if strings.Contains(text, "# Findings") || strings.Contains(text, "# Restart") {
			t.Error("merged fix has wrong obligations")
		}
	} else {
		requireText(t, text, "# Restart")
	}
	requireText(t, requestText(req), "# Goal", "# Merged tree")
	retainedCall := false
	for _, item := range req.Items {
		if item.Name == "write_file" && strings.Contains(item.Arguments, "changed/file.go") {
			retainedCall = true
		}
	}
	if !retainedCall {
		t.Error("fix round discarded the implementer conversation")
	}
	if f.branchHead("main") != next.Base {
		t.Error("unchecked merged tree advanced main")
	}
}

func assertMergedFixDone(t *testing.T, f *fixture, g *mergedCheck) {
	merge, next := mergedFixRecord(t, f)
	runs := f.runs("t1")
	if merge.Failure != graph.MergedGateFailed || len(g.trees) != 2 || f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != next.Candidate {
		t.Fatalf("wrong completion: %+v %+v", f.task("t1"), runs)
	}
	checkMergedFixRows(t, runs, merge, next)
	if err := checkImplementOrder(runs); err != nil {
		t.Fatal(err)
	}
	if f.parents(next.Candidate)[0] != next.Base || f.parents(next.Candidate)[1] != merge.CandidateCommit {
		t.Error("wrong merge parents")
	}
}

func checkMergedFixRows(t *testing.T, runs []store.Run, merge store.Run, next *mergedNext) {
	captures, gates, reviews, merges := runsAt(runs, "capture"), runsAt(runs, "gate"), runsAt(runs, "review"), runsAt(runs, "merge")
	if len(captures) != 2 || len(gates) != 3 || len(reviews) != 1 || len(merges) != 2 {
		t.Fatalf("stages repeated or skipped: %+v", runs)
	}
	if gates[1].ID != next.GateRun || !integrationGate(gates[2]) || gates[2].BaseCommit != next.Base || gates[2].CandidateCommit != next.Candidate || merges[1].ID >= gates[2].ID || gates[2].Status != "succeeded" {
		t.Fatal("unchanged merged round did not rerun integration gate")
	}
	var capture attemptRunResult
	if err := json.Unmarshal([]byte(captures[1].Result), &capture); err != nil || capture.CandidateCommit != next.Candidate {
		t.Error("unchanged capture lost merged commit")
	}
}

func TestE2EMergedGateFailureContinuesAttempt(t *testing.T) {
	t.Parallel()
	f, g := newGitMergedFix(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		checkMergedRequest(t, f, req, true)
		return submitMergedFix(), nil
	})
	f.done()
	assertMergedFixDone(t, f, g)
	impl := runsAt(f.runs("t1"), "implement")
	if len(impl) != 2 || impl[1].Round != 2 || strings.Contains(impl[1].Result, "continued_from") {
		t.Fatal("not a fresh-budget fix round")
	}
}

func TestMergedGateFailureAtRoundCapConsumesAttempt(t *testing.T) {
	t.Parallel()
	f, g := newMergedCheck(t, goPackageFailure("FAIL\texample.org/project/changed\t0.100s\n", ""), "changed/file.go")
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 1 || merges[0].Failure != graph.MergedGateFailed || mergeContinue(merges[0]) != nil || len(g.trees) != 1 {
		t.Fatal("round cap opened continuation")
	}
	if f.task("t1").BlockedReason != "merged_gate_failed" || len(runsAt(f.runs("t1"), "implement")) != 1 {
		t.Fatal("round cap did not consume attempt")
	}
}

// Seed using real engine stages up to the persisted continuation boundary.
func seedMergeReady(t *testing.T, f *fixture) *attemptState {
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	return a
}

func seedMergedBoundary(t *testing.T, f *fixture) *attemptState {
	a := seedMergeReady(t, f)
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.MergedGateFailed {
		t.Fatalf("merge: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	return a
}

func openMergedImplement(t *testing.T, f *fixture, a *attemptState, requested bool) {
	f.e.continueMergedRound(a)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if !requested {
		return
	}
	if err := f.e.moveMergedTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	items := append([]codex.Item(nil), spec.Prior.Items...)
	items = append(items, codex.Item{Kind: "message", Role: "user", Text: spec.RoundMessage})
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: items}, f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Checking merged tree"}), f.clock.Now())
}

func TestRestartAfterMergedGateContinue(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestRestartAfterMergedGateContinue") {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()
			mode := variant.name
			f, g := mergedFixFrom(t, variant.maker())
			a := seedMergedBoundary(t, f)
			if mode != "merge boundary" {
				openMergedImplement(t, f, a, mode == "requested")
			}
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			prior := f.e.continued[taskKey{"g1", "t1"}]
			_, next := mergedFixRecord(t, f)
			if prior == nil || prior.base != next.Base || prior.candidate != next.Candidate || prior.entry != "implement" || prior.round != 2 {
				t.Fatalf("restart lost continuation: %+v %s", prior, f.log.String())
			}
			if mode == "requested" && (prior.spentTokens != 6 || prior.continuedFrom == 0) {
				t.Fatal("same round budget not carried")
			}
			if mode != "requested" && (prior.spentTokens != 0 || prior.continuedFrom != 0) {
				t.Fatal("new round inherited budget")
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				checkMergedRequest(t, f, req, mode != "requested")
				return submitMergedFix(), nil
			})
			f.done()
			assertMergedFixDone(t, f, g)
		})
	}
}

func TestProviderFailureAfterMergedGateContinue(t *testing.T) {
	t.Parallel()
	for _, requested := range []bool{false, true} {
		name := "before request"
		if requested {
			name = "requested"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, g := newMergedFix(t)
			a := seedMergedBoundary(t, f)
			openMergedImplement(t, f, a, requested)
			closeProviderRun(t, f, a.runID, graph.ProviderUnavailable)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				checkMergedRequest(t, f, req, !requested)
				return submitMergedFix(), nil
			})
			f.done()
			assertMergedFixDone(t, f, g)
			impl := runsAt(f.runs("t1"), "implement")
			if len(impl) != 3 || impl[2].Attempt != 1 || impl[2].Round != 2 {
				t.Fatal("provider failure consumed attempt")
			}
			var result attemptRunResult
			_ = json.Unmarshal([]byte(impl[2].Result), &result)
			if requested != (result.ContinuedFrom == impl[1].ID) {
				t.Error("wrong continuation budget provenance")
			}
		})
	}
}
