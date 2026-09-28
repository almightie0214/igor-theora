package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestStudioRuntimeStopsAdmission(t *testing.T) {
	rt, err := openRuntime(context.Background(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if rt.agents == nil || rt.root.studio == nil || rt.agents.store != rt.root.studio {
		t.Fatal("Studio owner and executor not composed from the same store")
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = rt.agents.DispatchNext(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "after-stop"}, AgentBinding{})
	if !errors.Is(err, studio.ErrUnavailable) {
		t.Fatalf("admission after stop: %v", err)
	}
}

func TestAgentAdmissionAndLateResult(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rt.Close() }()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "agent-claim")
	publish := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	b := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(publish.Registry.Roles[0].ID)}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}, Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}
	m, err := rt.agents.admit(ctx, q, b)
	if err != nil {
		t.Fatal(err)
	}
	assertAgentAdmissionIdentity(t, m, q, revision)
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "completed", Output: &studio.LoopOutput{Contract: "implementation_result", Summary: "done", Reference: "artifact:exact"}, Budget: &studio.BudgetSummary{}}
	raw, _ := json.Marshal(r.Output)
	r.OutputDigest = sha256.Sum256(raw)
	command, err := normalizeAgentResult(q, m, r, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	stale := command
	stale.ClaimToken = "wrong"
	assertStaleSettlement(t, ctx, rt.root.flow, stale, "stale token")
	receipt, err := rt.root.flow.Settle(ctx, command)
	if err != nil || receipt.Artifacts["out"].ProducerRun != q.RunID {
		t.Fatalf("artifact: %+v %v", receipt, err)
	}
	q = harnessClaim(t, rt.root.flow, "next-claim")
	late := agentResultCommand(q)
	late.Class, late.EffectState = "parked", "settled"
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	assertStaleSettlement(t, ctx, rt.root.flow, late, "late epoch")
}

func assertAgentAdmissionIdentity(t *testing.T, m studio.RunManifest, q flow.ExecutionRequest, revision crew.ConfigRevision) {
	t.Helper()
	if m.Admission.Origin.NodeRun.ExecutorKey != q.ExecutorKey || m.Admission.Origin.NodeRun.ClaimToken != q.ClaimToken {
		t.Fatal("request changed")
	}
	var material crew.SnapshotMaterial
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	if material.Agent.ID == "" || material.ConfigRevision != revision.Revision || material.ConfigDigest != revision.Digest {
		t.Fatal("Studio identity missing from admission", material)
	}
}

func assertStaleSettlement(t *testing.T, ctx context.Context, root flow.Root, command flow.SettleCommand, label string) {
	t.Helper()
	if _, err := root.Settle(ctx, command); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatalf("%s: %v", label, err)
	}
}

func TestProviderFailureRemainsNodeScoped(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "failure-claim")
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: string(studio.ProviderFailure), Budget: &studio.BudgetSummary{Unsettled: []string{"lost-response"}}}
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, errors.New("provider unavailable"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.root.flow.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	// Runtime stays available; no Bridge terminal event is emitted by dispatch.
	live, done, err := rt.agents.begin(ctx)
	if err != nil || live.Err() != nil {
		t.Fatalf("provider stopped Bridge: %v", err)
	}
	done()
	next, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "after-failure", ReplayClass: q.ReplayClass})
	if err != nil || next.Request != nil {
		t.Fatalf("unknown effect replay: %+v %v", next, err)
	}
}

func TestAgentStopDrainsBeforeStoreShutdown(t *testing.T) {
	rt, err := openRuntime(context.Background(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, done, err := rt.agents.begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- rt.Close() }()
	<-ctx.Done()
	select {
	case <-closed:
		t.Fatal("closed before settlement drained")
	default:
	}
	if _, err := rt.agents.store.CreateRoom(context.Background(), "project", "settlement"); err != nil {
		t.Fatal(err)
	}
	done()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not drain")
	}
}

func TestNormalizedStudioResultPreservesFenceAndUnknown(t *testing.T) {
	q := flow.ExecutionRequest{Project: "project", RunID: "node-run", Epoch: 7, ClaimToken: "token", ReplayClass: flow.ReplayUnknown}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	m.Admission.Crew, _ = json.Marshal(crew.SnapshotMaterial{ConfigRevision: 7, ConfigDigest: crew.Digest{1}, Agent: crew.Agent{ID: "agent"}})
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "completed", Output: &studio.LoopOutput{Contract: "implementation_result", Summary: "done", Reference: "artifact:source"}, Budget: &studio.BudgetSummary{Unsettled: []string{"dispatch"}}}
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Class != "effect_unknown" || c.EffectState != "unknown" || len(c.Outputs) != 0 {
		t.Fatalf("unknown promoted: %+v", c)
	}
	if c.Epoch != q.Epoch || c.ClaimToken != q.ClaimToken || c.RunID != q.RunID || c.AgentRun != string(m.ID) || c.ManifestDigest != m.Digest {
		t.Fatal("lost claim fence")
	}
	r.ManifestDigest = [32]byte{2}
	if _, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil); err == nil {
		t.Fatal("foreign manifest accepted")
	}
}

func TestAgentWorkStopIsNotSuccessfulArtifact(t *testing.T) {
	q, m, r := agentWorkStopResult(t)
	c, err := normalizeAgentResult(q, m, r, AgentBinding{Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}, nil)
	if err != nil || c.Class != "parked" || c.Reason != "work_blocked" || c.Stop == nil || c.Stop.Completed == nil || len(c.Outputs) != 0 {
		t.Fatal(c, err)
	}
	r.Budget.UnsettledEffects = []string{"process"}
	c, err = normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil || c.Class != "effect_unknown" || c.EffectState != "unknown" || c.Stop != nil {
		t.Fatal("unknown effect was settled by model stop", c, err)
	}
}

func TestAgentCancellationIgnoresModelWorkStop(t *testing.T) {
	q, m, r := agentWorkStopResult(t)
	r.Outcome = "cancelled"
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil || c.Class != "effect_unknown" || c.Stop != nil {
		t.Fatal("cancellation was settled by model stop", c, err)
	}
}

func TestAgentBudgetExhaustionIgnoresModelWorkStop(t *testing.T) {
	q, m, r := agentWorkStopResult(t)
	r.Outcome = "budget_exhausted"
	r.Budget.Reason, r.Budget.RemainingWork = "token_limit", "resume after explicit budget approval"
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil || c.Class != "budget_exhausted" || c.Stop != nil || c.RemainingWork != r.Budget.RemainingWork {
		t.Fatal("budget boundary was replaced by model stop", c, err)
	}
}

func agentWorkStopResult(t *testing.T) (flow.ExecutionRequest, studio.RunManifest, studio.LoopResult) {
	t.Helper()
	q := flow.ExecutionRequest{Project: "project", RunID: "node-run", Epoch: 7, ClaimToken: "token", ReplayClass: flow.ReplayUnknown}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	stop := &studio.WorkStop{Reason: "input unavailable", Completed: []string{}, Remaining: []string{"finish work"}, Evidence: []string{"source:input"}, ResumeCondition: "input is supplied", NextAction: "supply input"}
	output := &studio.LoopOutput{Contract: "implementation_result", Summary: "partial work", Stop: stop}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "completed", Output: output, OutputDigest: sha256.Sum256(raw), Budget: &studio.BudgetSummary{}}
	return q, m, r
}
