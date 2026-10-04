package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFreshRecoveryReplacementLateOriginalUsage(t *testing.T) {
	s, first, firstCall, terminal := settledConfirmationFixture(t)
	original, err := s.Manifest(t.Context(), first.Lane, first.Run)
	if err != nil {
		t.Fatal(err)
	}
	terminal.ManifestDigest = original.Digest
	if err := s.saveLoop(t.Context(), &terminal); err != nil {
		t.Fatal(err)
	}
	crew, err := CaptureCrewMaterial(original.Admission.Crew, sha256.Sum256(original.Admission.Crew))
	if err != nil {
		t.Fatal(err)
	}
	command := recoveryCommand(t, original, crew)
	prepareRecoveryUsageSession(t, s, &command)
	fresh, err := s.AdmitFreshWork(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane}); err != nil {
		t.Fatal(err)
	}
	second := recoveryUsageDispatch(t, s, first, fresh)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nativeFinalStream()) }))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	selected, _, err := s.SelectCall(t.Context(), SelectionCommand{Lane: second.Lane, Run: second.Run, Invocation: second.Request.ID, Dispatch: second.Request.ID + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	second.Selection = selected.ID
	secondCall, err := e.Dispatch(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	next := admitReplacementOfFresh(t, s, command, fresh)
	if _, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane}); err != nil {
		t.Fatal(err)
	}
	third := recoveryUsageDispatch(t, s, second, next)
	selection, reservation := successorReservationFixture(t, s, third)
	for _, confirmation := range []CallConfirmation{optionalUsageConfirmation(first, firstCall), optionalUsageConfirmation(second, secondCall)} {
		if err := e.ConfirmCall(t.Context(), confirmation); err != nil {
			t.Fatal("original usage", err)
		}
		if err := e.ConfirmCall(t.Context(), confirmation); err != nil {
			t.Fatal("idempotent original usage", err)
		}
	}
	assertRecoveryUsageAccount(t, s, first.Run, second.Run, third.Run, selection, reservation)
}

func prepareRecoveryUsageSession(t *testing.T, s *Store, c *AdmissionCommand) {
	t.Helper()
	q := c.Origin.WorkExecution
	q.ContextKey = "recovered-usage"
	p, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "recovered-usage-session", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(q, p)
}

func recoveryUsageDispatch(t *testing.T, s *Store, previous CodexDispatchCommand, m RunManifest) CodexDispatchCommand {
	t.Helper()
	c := previous
	c.Run, c.Lane, c.Selection = m.ID, m.Admission.Lane, ""
	c.Request.ID, c.Request.Session = string(m.ID)+"-inv-1", m.Admission.Session
	c.Request.Instructions = nil
	c.Request.Content = c.Request.Content[len(c.Request.Content)-1:]
	v, err := s.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "retained work", RemainingWork: "finish", Request: c.Request})
	if err != nil {
		t.Fatal(err)
	}
	c.Request, c.ContextView = *v.Invocation, v.ID
	return c
}

func assertRecoveryUsageAccount(t *testing.T, s *Store, first, second, third AgentRunID, selection string, reservation []byte) {
	t.Helper()
	var after, result []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_call_operations WHERE selection=?`, selection).Scan(&after); err != nil || !bytes.Equal(after, reservation) {
		t.Fatal("E2 reservation changed", err)
	}
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, second).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("E1 result manufactured", err)
	}
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		for _, source := range []AgentRunID{first, second} {
			head, b, err := loadCallBudget(t.Context(), tx, source)
			if err != nil {
				return err
			}
			if head != third || len(b.InvocationSettlements) != 2 || b.Steps != 2 {
				t.Fatal("old usage escaped shared cumulative account", head, b.Steps, len(b.InvocationSettlements))
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
