package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func tokenSubmissionRecoveryFixture(t *testing.T, configure ...func(*AdmissionCommand)) (*Store, LoopCommand, LoopResult, *SubmissionRecoveryEvidence) {
	t.Helper()
	s, command, proof := submissionContinuationFixture(t, true, configure...)
	result, _, err := s.beginLoop(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	return s, command, result, proof
}

func submissionContinuationFixture(t *testing.T, recovery bool, configure ...func(*AdmissionCommand)) (*Store, LoopCommand, *SubmissionRecoveryEvidence) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "submission-budget.sqlite"))
	c := manifestFixture(t, s)
	var crew map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Role"].(map[string]any)["ID"] = "implementer"
	crew["Role"].(map[string]any)["Output"] = "implementation_result"
	raw, _ := json.Marshal(crew)
	var err error
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	tokenPolicyFixture(t, &c, &admittedRoute{})
	for _, apply := range configure {
		apply(&c)
	}
	old, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	terminal, _, err := s.beginLoop(t.Context(), LoopCommand{Lane: c.Lane, Run: old.ID})
	if err != nil {
		t.Fatal(err)
	}
	terminal.Run, terminal.ManifestDigest, terminal.Outcome = old.ID, old.Digest, "completed"
	terminal.Output = &LoopOutput{Contract: "implementation_result", Summary: "original submission lacks explicit scope"}
	if err = s.saveLoop(t.Context(), &terminal); err != nil {
		t.Fatal(err)
	}
	q := *old.Admission.Origin.WorkExecution
	proof := &SubmissionRecoveryEvidence{WorkflowRun: q.WorkflowRun, WorkUnit: q.WorkUnit, SourceRun: q.RunID, OutputContract: "implementation_result", ResultDigest: [32]byte{1}, ContinuationReceipt: [32]byte{2}, NotStartedReceipt: [32]byte{3}}
	q.RunID, q.ContinuationRun = "continued-submission", q.RunID
	q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContinuationRun, q.ContinuationRun, q.ContinuationRun
	if recovery {
		q.SubmissionRecovery = proof
	}
	c.Origin.WorkExecution = &q
	next, err := s.AdmitWorkContinuation(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Lane: next.Admission.Lane, Run: next.ID}
	return s, command, proof
}

func TestTokenObservationCarriesCurrentSubmissionRecovery(t *testing.T) {
	s, c, result, proof := tokenSubmissionRecoveryFixture(t)
	wantSource := proof.SourceRun
	proof.SourceRun = "caller-mutated"
	cheap, err := s.tokenObservation(t.Context(), c, &result, false)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.tokenObservation(t.Context(), c, &result, true)
	if err != nil || cheap.Work != detail.Work {
		t.Fatal("observation fence mismatch", err)
	}
	var work tokenWorkEvidence
	if err := json.Unmarshal(detail.Evidence, &work); err != nil {
		t.Fatal(err)
	}
	e := work.SubmissionRecovery
	assertCurrentSubmissionRecoveryEvidence(t, e, wantSource)
	result.Output = &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "corrected"}
	after, err := s.tokenObservation(t.Context(), c, &result, true)
	if err != nil || after.Work == cheap.Work {
		t.Fatal("corrected submission did not change observation", err)
	}
	if err := json.Unmarshal(after.Evidence, &work); err != nil {
		t.Fatal(err)
	}
	if work.SubmissionRecovery.CorrectionRequired || !work.SubmissionRecovery.CurrentOutputAccepted {
		t.Fatal("current corrected output still requires correction")
	}
}

func assertCurrentSubmissionRecoveryEvidence(t *testing.T, e *tokenSubmissionRecovery, wantSource string) {
	t.Helper()
	if e == nil || e.OwnerEvidence.SourceRun != wantSource || !e.CorrectionRequired || e.PriorOutputAccepted || !e.PriorOutputPresent || e.PriorSubmittedPathsPresent || e.PriorExcludedInventoryAcknowledgmentPresent {
		t.Fatal("historical output was treated as corrected", e)
	}
	if e.RequiredFields[2] != "submitted_paths" || e.OptionalFields[0] != "excluded_inventory" || !e.CurrentOwnerValidationRequired || e.IgnoredUntrackedContentsSubmitted {
		t.Fatal("current submission contract absent", e)
	}
}

func TestSubmissionRecoveryPreflightPreservesSupervisorDecision(t *testing.T) {
	s, c, result, _ := tokenSubmissionRecoveryFixture(t)
	ledger := &tokenCheckpointLedger{}
	c.AllocationPort = &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}
	c.conductor = func(_ctx context.Context, request budgetplan.Request) (budgetplan.Assessment, error) {
		var work tokenWorkEvidence
		if err := json.Unmarshal(request.Observation.Evidence, &work); err != nil {
			t.Fatal(err)
		}
		if work.SubmissionRecovery == nil {
			t.Fatal("supervisor lacks current owner facts")
		}
		return budgetplan.Assessment{Request: request.ID, State: "recovery_required", Evidence: []string{"fixture independent recovery decision"}, Recovery: "inspect remaining context"}, nil
	}
	stopped, err := NewAgentExecutor(s, ExecutionAuthority{}).superviseTokens(t.Context(), c, &InvocationRequest{}, &result)
	if err != nil || !stopped || result.Outcome != "budget_exhausted" || result.InvocationOrdinal != 0 {
		t.Fatal("owner facts overrode preflight", stopped, result.Outcome, err)
	}
}

func TestSubmissionRecoveryCaptureRejectsInvalidScope(t *testing.T) {
	s, c, _, _ := tokenSubmissionRecoveryFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	q := *m.Admission.Origin.WorkExecution
	q.SubmissionRecovery = new(*q.SubmissionRecovery)
	q.SubmissionRecovery.WorkUnit = "unrelated"
	if _, err := CaptureWorkExecutionRequest(q); !errors.Is(err, ErrConflict) {
		t.Fatal("stale admission recovery accepted", err)
	}
}

func TestSubmissionRecoveryPreflightPreservesNumericCeiling(t *testing.T) {
	s, c, result, _ := tokenSubmissionRecoveryFixture(t, func(c *AdmissionCommand) {
		c.Budget.Allocation.Maximum = new(uint64(0))
	})
	ledger := &tokenCheckpointLedger{}
	c.AllocationPort = &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}
	c.conductor = func(_ context.Context, request budgetplan.Request) (budgetplan.Assessment, error) {
		return budgetplan.Assessment{Request: request.ID, State: "advancing", Evidence: []string{"submission correction remains"}, Plan: "correct explicit scope", Assumptions: "one correction call", Confidence: "medium", MarginBasis: "no extra margin", Remaining: []budgetplan.WorkEstimate{{Work: "submission correction", Basis: "current owner contract", Calls: 1, InputPerCall: 1, OutputPerCall: 1}}}, nil
	}
	_, err := NewAgentExecutor(s, ExecutionAuthority{}).superviseTokens(t.Context(), c, &InvocationRequest{}, &result)
	if !errors.Is(err, budgetplan.ErrCeiling) || result.InvocationOrdinal != 0 || len(ledger.grants) != 0 {
		t.Fatal("submission owner evidence changed numeric ceiling", err)
	}
}

func TestSubmissionRecoveryContractMatchesOwnerValidation(t *testing.T) {
	for _, contract := range []string{"implementation_result", "revised_artifact"} {
		e := currentSubmissionRecovery(&WorkExecutionRequest{SubmissionRecovery: &SubmissionRecoveryEvidence{OutputContract: contract}}, nil)
		fields := map[string]any{"contract": contract, "summary": "current correction", "submitted_paths": []string{}}
		assertSubmissionRecoveryContractFields(t, e.RequiredFields, fields, contract)
	}
	if err := validateSubmissionRecoveryCrew(AdmissionSnapshot{}); err != nil {
		t.Fatal("ordinary admission requires recovery", err)
	}
}

func assertSubmissionRecoveryContractFields(t *testing.T, required [3]string, fields map[string]any, contract string) {
	t.Helper()
	for _, missing := range append([]string{""}, required[:]...) {
		candidate := make(map[string]any, len(fields))
		for name, value := range fields {
			if name != missing {
				candidate[name] = value
			}
		}
		raw, _ := json.Marshal(candidate)
		var output LoopOutput
		err := decodeSubmissionJSON(raw, &output)
		if err == nil {
			err = validateLoopOutput(&output, contract)
		}
		if (err == nil) != (missing == "") {
			t.Fatal("observation fields differ from compiled owner contract", missing, err)
		}
	}
}
