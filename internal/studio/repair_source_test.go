package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestRepairSourceUsesCurrentUsageAndEffectFence(t *testing.T) {
	s, _, m, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	q := m.Admission.Origin.WorkExecution
	available, err := s.InspectRepairSource(ctx, q.Project, q.RunID, BudgetSnapshot{InputTokens: &BudgetLimit{Value: 124}})
	if err != nil || !available.EffectsSettled || !available.BudgetAvailable || available.Budget.InputTokens != 123 {
		t.Fatal("missing current usage", available, err)
	}
	limited, err := s.InspectRepairSource(ctx, q.Project, q.RunID, BudgetSnapshot{InputTokens: &BudgetLimit{Value: 123}})
	if err != nil || limited.BudgetAvailable || !limited.EffectsSettled {
		t.Fatal("reset cumulative usage", limited, err)
	}
	budget := available.Budget
	budget.UnsettledEffects = []string{"pending-effect"}
	if err = s.recordBudget(ctx, m.ID, budget); err != nil {
		t.Fatal(err)
	}
	unknown, err := s.InspectRepairSource(ctx, q.Project, q.RunID, BudgetSnapshot{})
	if err != nil || unknown.EffectsSettled || unknown.BudgetAvailable {
		t.Fatal("unsettled effect became repair permission", unknown, err)
	}
	if _, err = s.InspectRepairSource(ctx, "foreign", q.RunID, BudgetSnapshot{}); err == nil {
		t.Fatal("cross-project source exposed")
	}
}

func TestRepairResponseReadsActualNestedEffectAndIdentity(t *testing.T) {
	m := RunManifest{ID: "run", Admission: AdmissionSnapshot{Lane: LaneRef{Room: RoomRef{Project: "p"}}}}
	out := DispatchEvidence{Dispatch: "dispatch", Operation: CallOperation{Binding: CallBinding{Project: "p", AgentRun: "run"}}, Invocation: &InvocationDispatchEvidence{Result: InvocationResult{Terminal: InvocationTerminal{Effect: "ended"}}}}
	raw, _ := json.Marshal(out)
	digest := sha256.Sum256(raw)
	if effect, err := repairResponseEffect(raw, digest[:], m, "dispatch"); err != nil || effect != "ended" {
		t.Fatal(effect, err)
	}
	out.Invocation.Result.Terminal.Effect = "unknown"
	raw, _ = json.Marshal(out)
	digest = sha256.Sum256(raw)
	if effect, err := repairResponseEffect(raw, digest[:], m, "dispatch"); err != nil || effect != "unknown" {
		t.Fatal(effect, err)
	}
	if _, err := repairResponseEffect(raw, digest[:], m, "foreign-dispatch"); err == nil {
		t.Fatal("foreign response accepted")
	}
}
