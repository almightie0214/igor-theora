package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func recoveryPreflightFixture(t *testing.T) (*Store, RunManifest) {
	t.Helper()
	s, c, result, _ := tokenSubmissionRecoveryFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest = c.Run, m.Digest
	ledger := &tokenCheckpointLedger{}
	c.AllocationPort = &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}
	c.conductor = func(_ context.Context, request budgetplan.Request) (budgetplan.Assessment, error) {
		return budgetplan.Assessment{Request: request.ID, State: "recovery_required", Recovery: "inspect current correction", Evidence: []string{"pre-worker recovery"}}, nil
	}
	if _, err := NewAgentExecutor(s, ExecutionAuthority{}).superviseTokens(t.Context(), c, &InvocationRequest{}, &result); err != nil {
		t.Fatal("prepare assessment", err)
	}
	if err := s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal("persist terminal stop", err)
	}
	m, err = s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal("reopen manifest", err)
	}
	return s, m
}

func TestWorkRecoveryProjectsExactCurrentPreflightStop(t *testing.T) {
	s, m := recoveryPreflightFixture(t)
	q := m.Admission.Origin.WorkExecution
	b := recoveryBinding(*q)
	b.Sources[0].Runs = append(b.Sources[0].Runs, q.SubmissionRecovery.SourceRun)
	slices.Sort(b.Sources[0].Runs)
	evidence, err := s.QueryWorkRecovery(t.Context(), b)
	if err != nil || evidence.PreflightStop == nil {
		t.Fatal("owner did not project preflight stop", err)
	}
	p := evidence.PreflightStop
	if p.SourceRun != q.RunID || p.AgentRun != string(m.ID) || p.ManifestDigest != m.Digest || p.TokenAssessment == "" {
		t.Fatal("preflight source binding changed", p)
	}
}

func TestWorkRecoveryPreflightStopRejectsWorkerAndMalformedSupervisorJournals(t *testing.T) {
	for _, journal := range []string{"worker-response-output-cleared", "missing-selection", "malformed-supervisor-selection", "mismatched-supervisor-operation", "supervisor"} {
		t.Run(journal, func(t *testing.T) {
			s, m := recoveryPreflightFixture(t)
			seedPreflightDispatchJournal(t, s, m, journal)
			err := s.transaction(t.Context(), func(tx *sql.Tx) error {
				proof, err := readWorkRecoveryPreflightStop(t.Context(), tx, m)
				if err != nil || (proof != nil) != (journal == "supervisor") {
					t.Fatal("worker absence inferred from current stop shape", proof, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The terminal result remains output=nil and otherwise matches preflight.
// The durable journal alone distinguishes later supervisory stops from startup.
func seedPreflightDispatchJournal(t *testing.T, s *Store, m RunManifest, journal string) {
	t.Helper()
	q := m.Admission.Origin.WorkExecution
	invocation := "worker-invocation"
	if journal != "worker-response-output-cleared" && journal != "missing-selection" {
		if err := s.db.QueryRow(`SELECT invocation FROM studio_token_assessments WHERE run_id=?`, m.ID).Scan(&invocation); err != nil {
			t.Fatal(err)
		}
	}
	selected := SelectionReceipt{ID: "current-selection", Binding: CallBinding{Project: q.Project, RunID: q.RunID, AgentRun: string(m.ID), Invocation: invocation, Dispatch: "current-dispatch", Epoch: q.Epoch, ClaimToken: q.ClaimToken}}
	operation := CallOperation{OperationID: selected.ID, Binding: selected.Binding}
	intent := DispatchEvidence{Dispatch: selected.Binding.Dispatch, Operation: operation}
	if journal != "missing-selection" {
		seedPreflightSelection(t, s, m, selected, operation, invocation, journal)
	}
	raw, _ := json.Marshal(intent)
	if journal == "missing-selection" {
		conn, err := s.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err = conn.ExecContext(t.Context(), `PRAGMA foreign_keys=OFF`); err != nil {
			t.Fatal(err)
		}
		defer conn.ExecContext(t.Context(), `PRAGMA foreign_keys=ON`)
		owner, _ := json.Marshal(studioCallOwner(selected.Binding))
		if _, err = conn.ExecContext(t.Context(), `INSERT INTO studio_http_intents VALUES(?,?,?,?)`, intent.Dispatch, owner, selected.ID, raw); err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, err := s.db.Exec(`INSERT INTO studio_http_intents VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, intent.Dispatch, m.ID, selected.ID, raw); err != nil {
		t.Fatal(err)
	}
	if journal == "worker-response-output-cleared" {
		digest := sha256.Sum256(raw)
		if _, err := s.db.Exec(`INSERT INTO studio_http_responses VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,'response',1,'response',?,?)`, intent.Dispatch, raw, digest[:]); err != nil {
			t.Fatal(err)
		}
	}
}

func seedPreflightSelection(t *testing.T, s *Store, m RunManifest, selected SelectionReceipt, operation CallOperation, invocation, journal string) {
	t.Helper()
	receipt, _ := json.Marshal(selected)
	if journal == "malformed-supervisor-selection" {
		receipt = []byte(`{}`)
	}
	if journal == "mismatched-supervisor-operation" {
		operation.Binding.AgentRun = "another-run"
	}
	raw, _ := json.Marshal(operation)
	if _, err := s.db.Exec(`INSERT INTO studio_selections VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?,?,1,0,'{}',?,0)`, selected.ID, m.ID, invocation, selected.Binding.Dispatch, "provider", receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO studio_call_operations VALUES(?,?)`, selected.ID, raw); err != nil {
		t.Fatal(err)
	}
}
