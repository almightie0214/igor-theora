package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestM10T13InheritedCheckpointReachesFlowSuccessor(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "checkpoint-claim")
	want := studio.ProgressCheckpoint{Step: 3, Invocation: "run-a-inv-3", ContextView: "run-a-view", Signal: "new_normalized_tool_material"}
	m := studio.RunManifest{ID: "run-b", Digest: [32]byte{1}}
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "budget_exhausted",
		Budget: &studio.BudgetSummary{Reason: "token_limit", Resumable: true, Checkpoint: want, CheckpointRun: "run-a", RemainingWork: "finish admitted work"}}
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var evidence struct{ Reference, CheckpointRun string }
	if err = json.Unmarshal([]byte(c.BudgetEvidence), &evidence); err != nil || evidence.CheckpointRun != "run-a" || evidence.Reference != "studio-run:run-b/budget" {
		t.Fatal("budget lineage lost", err)
	}
	if _, err = rt.root.flow.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	rt, err = openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.flow.ResumeParked(ctx, flow.ResumeParkedCommand{Project: q.Project, CommandID: "checkpoint-resume", ExpectedRun: q.RunID, BudgetReference: "approved-new-budget"}); err != nil {
		t.Fatal(err)
	}
	startFlowFixture(t, rt.root.flow, q.Project, "checkpoint-explicit-start")
	next := harnessClaim(t, rt.root.flow, "checkpoint-successor")
	var got studio.ProgressCheckpoint
	if err = json.Unmarshal(next.Checkpoint, &got); err != nil || got != want {
		t.Fatalf("Flow successor lost originating work: got=%+v want=%+v err=%v", got, want, err)
	}
	if next.RemainingWork != r.Budget.RemainingWork || next.BudgetReference != "approved-new-budget" {
		t.Fatal("continuation authority changed")
	}
}

func TestM10T13CurrentProgressTakesPrecedence(t *testing.T) {
	m := studio.RunManifest{ID: "run-b", Digest: [32]byte{1}}
	want := studio.ProgressCheckpoint{Step: 4, Invocation: "run-b-inv-4"}
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "budget_exhausted", Progress: want,
		Budget: &studio.BudgetSummary{Checkpoint: studio.ProgressCheckpoint{Step: 3, Invocation: "run-a-inv-3"}, CheckpointRun: "run-a"}}
	c, err := normalizeAgentResult(flow.ExecutionRequest{}, m, r, AgentBinding{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got studio.ProgressCheckpoint
	if err = json.Unmarshal(c.Checkpoint, &got); err != nil || got != want {
		t.Fatal("new work replaced by inherited checkpoint", err)
	}
}
