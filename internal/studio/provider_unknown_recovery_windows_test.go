package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestUnknownHTTPKnownUsageStillRejectsFreshAdmission(t *testing.T) {
	s, c, authority := productionRouteSetup(t, false)
	sendUnknownTaskRequest(t, s, authority, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "provider-unknown-transport", WindowSteps: 2}})
	var dispatch string
	if err := s.db.QueryRow(`SELECT dispatch FROM studio_http_intents LIMIT 1`).Scan(&dispatch); err != nil {
		t.Fatal(err)
	}
	out, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, dispatch)
	if err != nil || out.Invocation == nil {
		t.Fatal(out, err)
	}
	before, _ := json.Marshal(out)
	confirmation := optionalUsageConfirmation(c, out)
	input, output := uint64(11), uint64(5)
	confirmation.Usage.Input = InvocationMeasure{Value: &input, Unit: "tokens", Inclusion: "total", Source: "provider_receipt"}
	confirmation.Usage.Output = InvocationMeasure{Value: &output, Unit: "tokens", Inclusion: "total", Source: "provider_receipt"}
	if err := NewCodexExecutor(s).ConfirmCall(t.Context(), confirmation); err != nil {
		t.Fatal(err)
	}
	assertKnownUsageUnknownProviderAccount(t, s, c, dispatch)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	crew, err := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	fresh := recoveryCommand(t, m, crew)
	evidence, err := s.QueryWorkRecovery(t.Context(), *fresh.Origin.WorkExecution.FreshRecovery)
	if err != nil || evidence.FreshEligible {
		t.Fatal("known usage released unknown provider recovery", evidence, err)
	}
	if _, err := s.AdmitFreshWork(t.Context(), fresh); !errors.Is(err, ErrConflict) {
		t.Fatal("unknown provider admitted replacement", err)
	}
	after, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, dispatch)
	raw, _ := json.Marshal(after)
	if err != nil || !bytes.Equal(before, raw) {
		t.Fatal("usage-only confirmation or admission rewrote original response", err)
	}
}

func assertKnownUsageUnknownProviderAccount(t *testing.T, s *Store, c CodexDispatchCommand, dispatch string) {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Unsettled) != 0 || len(b.UnsettledEffects) != 1 || b.UnsettledEffects[0] != dispatch || runBudgetSettled(b) {
		t.Fatalf("usage settlement erased provider uncertainty: %+v", b)
	}
	input, output := b.InvocationMeterTotal("input"), b.InvocationMeterTotal("output")
	if input.Value == nil || output.Value == nil || *input.Value != 11 || *output.Value != 5 {
		t.Fatal("verified usage did not settle original invocation", input, output)
	}
}
