package studio

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestFreshRecoveryReplacementPreservesOriginSealAndProgress(t *testing.T) {
	s, command, original, _ := admittedProgressFixture(t)
	fresh, err := s.AdmitFreshWork(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Budget.Checkpoint = ProgressCheckpoint{Step: 2, Report: "verified E1 work"}
	r.Budget.CheckpointRun = fresh.ID
	if err := s.recordBudget(t.Context(), fresh.ID, *r.Budget); err != nil {
		t.Fatal(err)
	}
	originalBytes, _ := json.Marshal(fresh.Admission)
	s, err = OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	next := admitReplacementOfFresh(t, s, command, fresh)
	continued, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil {
		t.Fatal("replacement budget claim", err)
	}
	if continued.Budget.Identity != r.Budget.Identity || continued.Budget.Checkpoint != r.Budget.Checkpoint || continued.Budget.CheckpointRun != fresh.ID || continued.Budget.InputTokens != r.Budget.InputTokens {
		t.Fatal("replacement lost cumulative account or E1 progress")
	}
	if !reflect.DeepEqual(next.Admission.Recovery, fresh.Admission.Recovery) || next.Admission.Recovery.PreviousRun != original.ID {
		t.Fatal("E0 source seal was rewritten to E1")
	}
	assertRetiredFreshHistory(t, s, fresh.ID, originalBytes)
}

func assertRetiredFreshHistory(t *testing.T, s *Store, run AgentRunID, originalBytes []byte) {
	t.Helper()
	var retained, result []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&retained); err != nil || !bytes.Equal(originalBytes, retained) {
		t.Fatal("E1 admission changed", err)
	}
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, run).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("E1 terminal was manufactured", err)
	}
}

func admitReplacementOfFresh(t *testing.T, s *Store, c AdmissionCommand, prior RunManifest) RunManifest {
	t.Helper()
	q := *prior.Admission.Origin.WorkExecution
	q.ReplacedRuns = append(append([]string(nil), q.ReplacedRuns...), q.RunID)
	q.ContextSourceRun, q.WorkspaceSourceRun, q.AccountingSourceRun = q.RunID, q.RunID, q.RunID
	q.RunID = "replacement-of-fresh"
	c.Origin.WorkExecution, c.Execution = &q, prior.Admission.Execution
	m, err := s.AdmitWorkContinuation(t.Context(), c)
	if err != nil {
		t.Fatal("replacement admission", err)
	}
	return m
}
