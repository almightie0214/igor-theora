//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Persist a real Studio terminal but deliberately omit Flow settlement. Reopen
// the owner stores rather than editing the budget head or synthesizing a retry.
func crashFixBeforeFlowSettlement(t *testing.T, rt *bridgeRuntime, config Config, b flow.GoalBundle, binding AgentBinding) *bridgeRuntime {
	t.Helper()
	ctx := context.Background()
	receipt, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "crashed-fix", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || receipt.Request == nil {
		t.Fatal(receipt, err)
	}
	q := *receipt.Request
	m, err := rt.agents.admit(ctx, q, binding)
	if err != nil {
		t.Fatal(err)
	}
	result, err := rt.agents.executor.ExecuteCodex(ctx, studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Progress: binding.Progress, Claim: &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}}, rt.agents.codex)
	if err != nil {
		t.Fatal(err)
	}
	command, err := normalizeAgentResult(q, m, result, binding, nil)
	if err != nil || command.Class != "success" {
		t.Fatal(command, err)
	}
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.root.flow.Recover(ctx); err != nil {
		reopened.Close()
		t.Fatal(err)
	}
	return reopened
}
