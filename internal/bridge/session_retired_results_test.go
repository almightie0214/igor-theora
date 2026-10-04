package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestRetiredTerminalResultObservedAfterRuntimeRestart(t *testing.T) {
	rt, config, q, m := retiredTerminalFixture(t)
	result := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "account_unavailable", Budget: &studio.BudgetSummary{RemainingWork: "retry after account correction"}}
	seedRetiredLoopResult(t, rt, m, result)
	expected, err := normalizeAgentResult(q, m, result, AgentBinding{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected.Calls = agentCallObservations(nil)
	startRetiredFixtureSuccessor(t, rt, q)
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	rt.agents.executor, rt.agents.codex = nil, nil
	before, err := rt.root.flow.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if err = rt.agents.observeRetiredResults(t.Context(), q.Project); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.ObserveExecution(t.Context(), expected); err != nil {
		t.Fatal("normal callback canonical changed", err)
	}
	assertRetiredResultIsolation(t, rt, q, m, before)
}

func retiredTerminalFixture(t *testing.T) (*bridgeRuntime, Config, flow.ExecutionRequest, studio.RunManifest) {
	t.Helper()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "old-work")
	c := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: c.Project, Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: "implementer"}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "original", Budget: studio.BudgetSnapshot{Source: "project"}}
	m, err := rt.agents.admit(t.Context(), q, b)
	if err != nil {
		t.Fatal(err)
	}
	return rt, config, q, m
}

// Inject only the missing Bridge callback boundary; Studio's sealing/read validation
// is exercised separately by TestCompletedLoopReadsOnlySealedExactEvidence.
func seedRetiredLoopResult(t *testing.T, rt *bridgeRuntime, m studio.RunManifest, r studio.LoopResult) {
	t.Helper()
	insertSettledWaitingLoop(t, rt, m)
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.database.Exec(`UPDATE studio_loops SET state='terminal',result=? WHERE run_id=?`, raw, m.ID); err != nil {
		t.Fatal(err)
	}
}

func startRetiredFixtureSuccessor(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) {
	t.Helper()
	caller := flow.ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "fixture"}
	target := flow.ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}
	if _, err := rt.root.flow.StopExecution(t.Context(), caller, flow.StopExecutionCommand{Target: target, CommandID: "stop-old", Reason: "new attempt"}); err != nil {
		t.Fatal(err)
	}
	p, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: target})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.root.flow.StartExecution(t.Context(), caller, flow.StartExecutionCommand{Target: target, CommandID: "start-new", Mode: p.Mode, ExpectedHoldGeneration: p.HoldGeneration, ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: p.Graphs, PreviewDigest: p.Digest, Reason: "new attempt"})
	if err != nil {
		t.Fatal(err)
	}
}

func assertRetiredResultIsolation(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, m studio.RunManifest, before flow.RuntimeQuery) {
	t.Helper()
	after, err := rt.root.flow.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil || !reflect.DeepEqual(before.Snapshot, after.Snapshot) || !reflect.DeepEqual(before.Tasks, after.Tasks) {
		t.Fatal("old result changed new workflow", err)
	}
	pending, err := rt.root.flow.PendingRetiredExecutionRequests(t.Context(), q.Project)
	if err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	retained, err := rt.agents.store.WorkExecutionManifest(t.Context(), string(q.Project), q.RunID)
	if err != nil || !reflect.DeepEqual(retained, m) {
		t.Fatal("old session changed", err)
	}
	var accepted int
	if err = rt.database.QueryRow(`SELECT count(*) FROM flow_work_results WHERE project=? AND execution_id=?`, q.Project, q.RunID).Scan(&accepted); err != nil || accepted != 0 {
		t.Fatal("old result accepted", accepted, err)
	}
}

func TestRetiredTerminalResultRejectsIdentityAndSkipsMissingEvidence(t *testing.T) {
	rt, _, q, m := retiredTerminalFixture(t)
	if _, found, err := rt.agents.retiredResultObservation(t.Context(), q, m); err != nil || found {
		t.Fatal(found, err)
	}
	seedRetiredLoopResult(t, rt, m, studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "account_unavailable"})
	if _, found, err := rt.agents.retiredResultObservation(t.Context(), q, m); err != nil || found {
		t.Fatal("missing budget observed", found, err)
	}
	q.ClaimToken = "forged"
	if _, _, err := rt.agents.retiredResultObservation(t.Context(), q, m); err == nil {
		t.Fatal("forged original claim accepted")
	}
}

func TestInvalidRetiredEvidenceDoesNotBlockCurrentWorkflow(t *testing.T) {
	for _, raw := range []string{`{"Run":"wrong-run"}`, `{`, `{"Budget":"wrong-type"}`} {
		t.Run(raw, func(t *testing.T) {
			rt, _, q, m := retiredTerminalFixture(t)
			seedRetiredLoopResult(t, rt, m, studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest})
			if _, err := rt.database.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, []byte(raw), m.ID); err != nil {
				t.Fatal(err)
			}
			startRetiredFixtureSuccessor(t, rt, q)
			if err := rt.agents.observeRetiredResults(t.Context(), q.Project); err != nil {
				t.Fatal("invalid retired evidence blocked current admission", err)
			}
			pending, err := rt.root.flow.PendingRetiredExecutionRequests(t.Context(), q.Project)
			if err != nil || len(pending) != 1 || pending[0].RunID != q.RunID {
				t.Fatal("invalid evidence released old protection", pending, err)
			}
			next := harnessClaim(t, rt.root.flow, "new-claim")
			if next.WorkflowRun == q.WorkflowRun {
				t.Fatal("old workflow dispatched")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := rt.agents.observeRetiredResults(ctx, q.Project); !errors.Is(err, context.Canceled) {
				t.Fatal("operational cancellation swallowed", err)
			}
		})
	}
}
