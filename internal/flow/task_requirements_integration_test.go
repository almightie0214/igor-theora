package flow

import (
	"reflect"
	"testing"
)

func TestTaskRequirementsIntegrationReleaseAtomicReplay(t *testing.T) {
	r, q := integrationPreparedGate(t)
	parkRequirementsIntegration(t, r, q)
	joinExecutionFixture(t, r, q.Project, q.RunID)
	b, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	caller := ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "amendment"}
	a := approveRequirements(t, r, b, caller, "amend-integration", "new reviewed requirements")
	if _, err = r.store.db.Exec(`CREATE TRIGGER fail_adoption AFTER INSERT ON flow_events WHEN json_extract(NEW.evidence,'$.Kind')='task_requirements_adopted' BEGIN SELECT RAISE(ABORT,'after release'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, q.Project, a.CommandID, commitRequirements); err == nil {
		t.Fatal("adoption fault not reached")
	}
	assertRequirementsReservation(t, r, q.Integration.Identity, true, 0)
	unchanged, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil || !reflect.DeepEqual(unchanged, b) {
		t.Fatal("failed adoption changed graph", err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER fail_adoption`); err != nil {
		t.Fatal(err)
	}
	adopted, err := r.ApplyTaskRequirements(t.Context(), caller, q.Project, a.CommandID, commitRequirements)
	if err != nil || adopted.State != "adopted" {
		t.Fatal(adopted, err)
	}
	assertRequirementsReservation(t, r, q.Integration.Identity, false, 1)
	replay, err := r.ApplyTaskRequirements(t.Context(), caller, q.Project, a.CommandID, func([]WorkRecoveryBinding, func([]WorkRecoveryBinding) error) error {
		t.Fatal("replay called guard")
		return nil
	})
	if err != nil || !reflect.DeepEqual(adopted, replay) {
		t.Fatal(replay, err)
	}
	assertRequirementsReservation(t, r, q.Integration.Identity, false, 1)
}

func TestTaskRequirementsRetainsUnknownIntegrationIntent(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	if _, err := r.AdmitIntegration(t.Context(), admission); err != nil {
		t.Fatal(err)
	}
	q := admission.Request
	parkRequirementsIntegration(t, r, q)
	b, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	caller := ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "amendment"}
	p, err := r.PreviewTaskRequirements(t.Context(), caller, q.Project, q.Goal, q.Task, "new requirements while effect unresolved")
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ApproveTaskRequirements(t.Context(), caller, TaskRequirementsCommand{CommandID: "unknown-integration", Preview: p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyTaskRequirements(t.Context(), caller, q.Project, a.CommandID, commitRequirements); err == nil {
		t.Fatal("unknown publication effect admitted amendment")
	}
	assertRequirementsReservation(t, r, q.Integration.Identity, true, 0)
	unchanged, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil || !reflect.DeepEqual(unchanged, b) {
		t.Fatal("unknown effect changed graph", err)
	}
}

func parkRequirementsIntegration(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	result := successResult(q)
	result.CommandID, result.ResultID = "park-requirements", "park-requirements"
	result.Class, result.EffectState, result.Outputs = "parked", "settled", nil
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
}

func assertRequirementsReservation(t *testing.T, r Root, identity string, reserved bool, releases int) {
	t.Helper()
	var actual bool
	var count int
	if err := r.store.db.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, identity).Scan(&actual); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_integration_releases WHERE reservation=?`, identity).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if actual != reserved || count != releases {
		t.Fatalf("reservation=%t releases=%d", actual, count)
	}
}
