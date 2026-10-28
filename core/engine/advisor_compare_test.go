package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAdvisorCompareContinuation(t *testing.T) {
	for _, lane := range []bool{false, true} {
		for _, child := range []bool{false, true} {
			t.Run(fmt.Sprintf("lane=%t/child=%t", lane, child), func(t *testing.T) {
				t.Parallel()
				checkAdvisorCompareRow(t, lane, child)
			})
		}
	}
}

func advisorCompareFixture(t *testing.T) (*fixture, compareMeta) {
	f := flowFixture(t)
	meta := compareMeta{Source: "original/task", Pair: 1, Base: f.base, Arm: "arm",
		Role: f.e.deps.Roles.Implementer, Grader: Role{Provider: "xai", Model: "fixed-grader"},
		Reviewer: Role{Provider: "claude", Model: "fixed-reviewer", Effort: "high", ServiceTier: "default", ContextTokens: 166667,
			Fallback: []codex.Target{{Provider: "xai", Model: "fixed-fallback", Effort: "low", ContextTokens: 120000}}},
		Contracts: strings.Repeat("a", 64)}
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, "UPDATE tasks SET compare=? WHERE goal_id='g1' AND id='t1'", string(data))
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	root := filepath.Join(".theora", "compare", "contracts", meta.Contracts, "roles", "advisor")
	f.write(filepath.Join(root, "agent.md"), strings.Repeat("Fixed arm advisor contract marker. ", 150))
	f.write(filepath.Join(root, "tools.md"), "Judge only the recorded source; use submit_advice.")
	return f, meta
}

func checkAdvisorCompareRow(t *testing.T, lane, child bool) {
	f, meta := advisorCompareFixture(t)
	a := laneAttempt(t, f)
	sourceParent, seq := advisorCompareSource(t, f, a, lane, child)
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	seen := make(chan codex.Request, 8)
	judgment := func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return advisorReply(flowRequestID(req), "redirect"), nil
	}
	f.provider.set("t1/fixed-reviewer", judgment)
	f.provider.set("t1/reviewer", judgment)
	before := f.provider.requestCount()
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.provider.requestCount() != before {
		t.Fatal("reset judged a source outside the current parent's fixed arm")
	}
	next, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || next == nil {
		t.Fatal("restart did not restore the comparison", next, err)
	}
	if err := f.e.openStage(f.ctx, next, "implement"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t1.txt", "continued fixed comparison"), nil
	})
	if err := f.e.implement(f.ctx, next); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 {
		t.Fatal("source did not run exactly once on parent reentry", len(seen))
	}
	checkAdvisorCompareRequest(t, <-seen, meta, sourceParent, seq)
	children := laneRows(t, f, sourceParent)
	want := 1
	if child {
		want = 2
	}
	if len(children) != want || children[want-1].Status != "succeeded" || children[want-1].ParentRun != sourceParent {
		t.Fatal("restored result lost its source ownership", children)
	}
	if f.provider.count("t1/reviewer") != 0 || f.task("t1").Compare != a.task.Compare {
		t.Fatal("continuation used global reviewer or changed comparison metadata")
	}
}

func advisorCompareSource(t *testing.T, f *fixture, a *attemptState, lane, child bool) (int64, int64) {
	originalParent := a.runID
	advisorCompareStop(t, f, a, lane, child)
	decisions, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(decisions) != 1 {
		t.Fatal("source not committed", decisions, err)
	}
	sourceParent := decisions[0].RunID
	if (sourceParent != originalParent) != lane {
		t.Fatal("wrong source parent", sourceParent, originalParent)
	}
	children := laneRows(t, f, sourceParent)
	want := 0
	if child {
		want = 1
	}
	if len(children) != want {
		t.Fatal("wrong interruption boundary", children)
	}
	if child && children[0].Status != "interrupted" {
		t.Fatal("child did not interrupt", children)
	}
	return sourceParent, decisions[0].Seq
}

func checkAdvisorCompareRequest(t *testing.T, req codex.Request, meta compareMeta, sourceParent, seq int64) {
	if req.Provider != meta.Reviewer.Provider || req.Model != meta.Reviewer.Model || req.Effort != meta.Reviewer.Effort || req.ServiceTier != meta.Reviewer.ServiceTier || !reflect.DeepEqual(req.Fallback, meta.Reviewer.Fallback) {
		t.Fatal("restored advisor lost fixed reviewer chain", req)
	}
	requireText(t, req.Instructions, "Fixed arm advisor contract marker.")
	requireText(t, requestText(req), fmt.Sprintf("Request ID: %d", seq), fmt.Sprintf("Parent run: %d", sourceParent), "base_commit: "+meta.Base, "중단 전 확정 결정")
}

func advisorCompareStop(t *testing.T, f *fixture, a *attemptState, lane, child bool) {
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	entered := make(chan struct{})
	if !child {
		scopeSQL(t, f, "CREATE TRIGGER stop_compare_advisor BEFORE INSERT ON runs WHEN NEW.stage='advisor' BEGIN SELECT RAISE(ABORT,'source connection interrupted'); END")
	} else {
		f.provider.set("t1/fixed-reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			close(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	parentCalls, laneCalls := 0, 0
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if laneRequestIndex(req) != 0 {
			laneCalls++
			if laneCalls == 1 {
				return response(flowDecision("중단 전 확정 결정")), nil
			}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		parentCalls++
		if parentCalls == 1 {
			if lane {
				return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "결정 기록 후 부모에게 보고"}}})), nil
			}
			return response(flowDecision("중단 전 확정 결정")), nil
		}
		if child {
			select {
			case <-entered:
			case <-ctx.Done():
			}
			cancel()
			return codex.Response{}, context.Canceled
		}
		return response(laneTerminal("submit")), nil
	})
	err := f.e.implement(ctx, a)
	if child && failure(err) != graph.Interrupted {
		t.Fatal("parent did not interrupt its running advisor", err)
	}
	if !child {
		scopeSQL(t, f, "DROP TRIGGER stop_compare_advisor")
	}
}
