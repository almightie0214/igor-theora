//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Use the real cumulative wall ceiling to park before the next HTTP dispatch.
func parkAndResumeFix(t *testing.T, rt *bridgeRuntime, b flow.GoalBundle, binding AgentBinding) AgentBinding {
	t.Helper()
	ctx := context.Background()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT summary FROM studio_budget_accounts`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget studio.BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	budget.WallMilliseconds = budget.Limits.WallMilliseconds.Value
	raw, _ = json.Marshal(budget)
	if _, err := rt.database.Exec(`UPDATE studio_budget_accounts SET summary=?`, raw); err != nil {
		t.Fatal(err)
	}
	parked, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fix-budget-park", ReplayClass: flow.ReplaySideEffectFree}, binding)
	if err != nil {
		t.Fatal(err)
	}
	var c flow.SettleCommand
	if err = rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, parked.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(raw, &c) != nil || c.Class != "budget_exhausted" {
		t.Fatalf("not budget parked: %s", raw)
	}
	if _, err = rt.root.flow.ResumeParked(ctx, flow.ResumeParkedCommand{Project: b.Project, CommandID: "resume-fix-budget", ExpectedRun: parked.RunID, BudgetReference: "fix-budget-approval"}); err != nil {
		t.Fatal(err)
	}
	limit := *binding.Budget.WallMilliseconds
	limit.Value *= 2
	binding.Budget.WallMilliseconds = &limit
	return binding
}
