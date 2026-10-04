package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestFixCannotBypassAdmissionOrResetUnknownUsage(t *testing.T) {
	s, c, old, terminal := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	if _, err := admitSessionFixture(s, ctx, AdmissionCommand{Lane: c.PreviousLane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &c.Request}, Crew: c.Crew, Execution: c.Execution, ContextView: "bypass", Budget: c.Budget}); err == nil {
		t.Fatal("generic admission bypass")
	}
	terminal.Budget.ReasoningUnsettled = []string{"meter-unknown"}
	terminal.Budget.CostUnsettled = []string{"cost-unknown"}
	raw, _ := json.Marshal(terminal)
	summary, _ := json.Marshal(terminal.Budget)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE studio_budget_accounts SET summary=? WHERE head=?`, summary, old.ID); err != nil {
		t.Fatal(err)
	}
	m, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.AdmitFix(ctx, c)
	if err != nil || !reflect.DeepEqual(m, again) {
		t.Fatal("reopen", err)
	}
	next, _, err := reopened.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil || len(next.Budget.ReasoningUnsettled) != 1 || len(next.Budget.CostUnsettled) != 1 {
		t.Fatal("unknown usage lost", err)
	}
}

func TestFixRejectsNonImplementationPredecessor(t *testing.T) {
	_, c, old, _ := fixFixture(t, "original_implementer_resume")
	previous := old
	var crew map[string]any
	if err := json.Unmarshal(previous.Admission.Crew, &crew); err != nil {
		t.Fatal(err)
	}
	crew["Role"].(map[string]any)["ID"] = "reviewer"
	previous.Admission.Crew, _ = json.Marshal(crew)
	a, err := fixAssignment(c.Request)
	if err != nil {
		t.Fatal(err)
	}
	if validateFixPredecessor(c, a, previous) == nil {
		t.Fatal("reviewer predecessor accepted")
	}
}

func TestFixChangedAssignmentAndCrewReplayRejected(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	if _, err := s.AdmitFix(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Request.ExecutorKey = "different"
	if _, err := s.AdmitFix(ctx, c); err == nil {
		t.Fatal("changed replay accepted")
	}
}
