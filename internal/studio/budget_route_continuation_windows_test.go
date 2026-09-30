package studio

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSupervisorRouteContinuationCannotChangeBudgetOrAuthority(t *testing.T) {
	for _, mode := range []string{"route-only", "ceiling", "agent", "contract", "wrong-source", "different-stop"} {
		t.Run(mode, func(t *testing.T) { assertSupervisorBudgetContinuation(t, mode) })
	}
}

func assertSupervisorBudgetContinuation(t *testing.T, mode string) {
	t.Helper()
	s, command, before, prior := stoppedSupervisorBudget(t, mode)
	budget := before.Admission.Budget
	var supervisor map[string]any
	_ = json.Unmarshal(budget.Supervisor, &supervisor)
	supervisor["Route"].(map[string]any)["Model"] = "replacement-model"
	switch mode {
	case "ceiling":
		budget.InputTokens = &BudgetLimit{Value: 1000000}
	case "agent":
		supervisor["Agent"].(map[string]any)["ID"] = "different-supervisor"
	case "contract":
		supervisor["Contract"].(map[string]any)["Content"] = "changed authority"
	}
	budget.Supervisor, _ = json.Marshal(supervisor)
	budget.PreviousRun = before.ID
	q := *before.Admission.Origin.WorkExecution
	q.ContinuationRun, q.RunID = q.RunID, "budget-route-successor"
	if mode == "wrong-source" {
		q.ContinuationRun = "unrelated-run"
	}
	crew, err := CaptureCrewMaterial(before.Admission.Crew, before.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	a := before.Admission
	next, err := admitSessionFixture(s, t.Context(), AdmissionCommand{Lane: a.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: budget})
	var continued LoopResult
	if err == nil {
		command.Run = next.ID
		continued, _, err = s.beginLoop(t.Context(), command)
	}
	if mode != "route-only" {
		if err == nil {
			t.Fatal("route repair changed budget/authority or accepted unrelated source", mode)
		}
		return
	}
	if err != nil || continued.Budget == nil || continued.Budget.Identity != prior.Identity {
		t.Fatal("route-only repair did not retain account", continued.Budget, err)
	}
	if !reflect.DeepEqual(continued.Budget.Limits.Allocation, prior.Limits.Allocation) || !reflect.DeepEqual(continued.Budget.InvocationMeters, prior.InvocationMeters) || continued.Budget.ApprovalReference != prior.ApprovalReference {
		t.Fatal("route repair replaced policy, consumption or approval")
	}
}

func stoppedSupervisorBudget(t *testing.T, mode string) (*Store, LoopCommand, RunManifest, BudgetSummary) {
	t.Helper()
	s, call, _ := configuredProductionRoute(t, false, func(c *AdmissionCommand, route *admittedRoute) {
		tokenPolicyFixture(t, c, route)
		var supervisor map[string]any
		_ = json.Unmarshal(c.Budget.Supervisor, &supervisor)
		supervisor["Route"].(map[string]any)["Role"] = "budget-conductor"
		c.Budget.Supervisor, _ = json.Marshal(supervisor)
	})
	command := LoopCommand{Lane: call.Lane, Run: call.Run, CodexComposition: true, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}
	r, fresh, err := s.beginLoop(t.Context(), command)
	if err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	r.Run, r.Outcome = call.Run, "account_unavailable"
	if mode == "different-stop" {
		r.Outcome = "completed"
	}
	if err := s.saveLoop(t.Context(), &r); err != nil {
		t.Fatal(err)
	}
	before, err := s.Manifest(t.Context(), call.Lane, call.Run)
	if err != nil {
		t.Fatal(err)
	}
	return s, command, before, *r.Budget
}
