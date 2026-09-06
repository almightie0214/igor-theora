package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCodexContextGrowthParksDurably(t *testing.T) {
	s, c, _, result, calls, err := runContextGrowthFixture(t, nil)
	if err != nil || result.Outcome != string(ContextCapacityExceeded) || result.Budget == nil || !result.Budget.Resumable {
		t.Fatalf("controlled park: outcome=%s err=%v", result.Outcome, err)
	}
	if calls != 1 || result.Budget.Steps != 1 || len(result.Budget.InvocationMeters) != 1 {
		t.Fatal("unexpected transport/consumption", calls, result.Budget)
	}
	assertContextParkRecovery(t, s, c, result)
}

func runContextGrowthFixture(t *testing.T, settlementError error) (*Store, CodexDispatchCommand, *CodexExecutor, LoopResult, int, error) {
	t.Helper()
	s, c, reserve := productionRouteFixture(t)
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(m.Admission.Execution.Workspace, "x"), []byte(strings.Repeat("<", MaxToolOutputBytes)), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(codecStream())) }))
	defer server.Close()
	executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, _ ReservationResult, out DispatchEvidence) error {
		if out.OAuth.NoDispatch {
			return settlementError
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	var mappings []NativeCallMapping
	dispatch := func(ctx context.Context, input InvocationRequest) (string, error) {
		selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http"}, reserve)
		if err != nil {
			return "", err
		}
		command := c
		command.Selection = selected.ID
		command.Request = input
		command.Mappings = mappings
		out, err := executor.Dispatch(ctx, command)
		if out.OAuth != nil {
			mappings = append(mappings, out.OAuth.Mappings...)
		}
		return out.Dispatch, err
	}
	a := NewAgentExecutor(s, nil, ReservationPort{})
	result, err := a.ExecuteNative(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "growth", WindowSteps: 2}}, c.Request, dispatch)
	return s, c, executor, result, calls, err
}

func TestCodexContextParkSettlementRecovery(t *testing.T) {
	failed := errors.New("fixture Flow settlement response lost")
	s, c, executor, result, calls, err := runContextGrowthFixture(t, failed)
	ctx := context.Background()
	if !errors.Is(err, failed) || result.Outcome != "interrupted" || calls != 1 {
		t.Fatal("failed settlement finalized", err)
	}
	v, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || v.Rejected == nil {
		t.Fatal("missing no-send receipt", err)
	}
	a := NewAgentExecutor(s, nil, ReservationPort{})
	if _, err = a.CompleteContextPark(ctx, c.Lane, c.Run, v.ID); err == nil {
		t.Fatal("unsettled reservation cleared")
	}
	var seq int
	var name, path string
	s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path)
	s.Shutdown()
	s.db.Close()
	_, s = openJournal(t, path)
	executor.store = s
	executor.port.Settle = func(context.Context, ReservationResult, DispatchEvidence) error { return nil }
	if err = executor.SettleContextPark(ctx, c.Lane, c.Run, v.ID); err != nil {
		t.Fatal(err)
	}
	a = NewAgentExecutor(s, nil, ReservationPort{})
	completed, err := a.CompleteContextPark(ctx, c.Lane, c.Run, v.ID)
	if err != nil || !completed.Budget.Resumable || completed.Budget.Steps != 1 {
		t.Fatal("no-send reconciliation failed", err)
	}
	replayed, err := a.CompleteContextPark(ctx, c.Lane, c.Run, v.ID)
	if err != nil || !reflect.DeepEqual(completed, replayed) {
		t.Fatal("controlled park replay", err)
	}
	assertContextParkRecovery(t, s, c, completed)
}

func TestNativeContextParkRequiresDurableProof(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	r := LoopResult{Outcome: "interrupted"}
	err := NewAgentExecutor(s, nil, ReservationPort{}).parkNativeContext(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run}, c.Request, ErrContextCapacity, &r)
	if !errors.Is(err, ErrContextCapacity) || r.Outcome != "interrupted" {
		t.Fatal("untrusted error treated as no-send proof")
	}
}

func assertContextParkRecovery(t *testing.T, s *Store, c CodexDispatchCommand, result LoopResult) {
	t.Helper()
	ctx := context.Background()
	var seq int
	var name, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	s.db.Close()
	_, s = openJournal(t, path)
	v, err := s.ContextView(ctx, c.Lane, c.Run, result.ContextView)
	if err != nil || v.Rejected == nil || v.Previous != c.ContextView {
		t.Fatal("rejected growth not durable", err)
	}
	var intents int
	s.db.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE run_id=?`, c.Run).Scan(&intents)
	if intents != 1 {
		t.Fatal("rejected turn wrote HTTP intent")
	}
	r := *v.Invocation
	r.Instructions = nil
	for i, item := range r.Content {
		if item.ID == "user" {
			r.Content = r.Content[i:]
			break
		}
	}
	resume := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Previous: v.ID, Checkpoint: v.Checkpoint, RemainingWork: v.RemainingWork, Request: r, Mappings: nil}
	// Rejected history includes native IDs; recover their mapping from the first receipt.
	first, err := s.DispatchEvidence(ctx, c.Lane, c.Run, result.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	resume.Mappings = first.OAuth.Mappings
	if _, err = s.ComposeInvocationContext(ctx, resume); !errors.Is(err, ErrContextUnchanged) {
		t.Fatal("unchanged rejected history resumed", err)
	}
	resume.Request.Content = []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "review"}}
	resume.Mappings = nil
	smaller, err := s.ComposeInvocationContext(ctx, resume)
	if err != nil || smaller.State != "ready" || smaller.Observation.EnvelopeBytes >= v.Observation.EnvelopeBytes {
		t.Fatal("smaller recovery context", err)
	}
	assertContextParkSuccessor(t, s, c, result, smaller)
}

func assertContextParkSuccessor(t *testing.T, s *Store, c CodexDispatchCommand, parked LoopResult, smaller ContextView) {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	crew, err := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	origin := m.Admission.Origin
	origin.NodeRun.RunID += "-resumed"
	budget := m.Admission.Budget
	budget.PreviousRun = c.Run
	next, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: crew, Execution: m.Admission.Execution, ContextView: smaller.ID, Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	port := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{true, 0, 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding) (ReservationResult, error) {
		return ReservationResult{ReservationID: "res-" + b.Dispatch, Binding: b}, nil
	}}
	firstID := fmt.Sprintf("%s-inv-1", next.ID)
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: next.ID, Invocation: firstID, Dispatch: firstID + "-http"}, port)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ComposeCodexRequest(ctx, c.Lane, next.ID, selected, CodexRequestInput{Content: []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: next.ID, Checkpoint: smaller.Checkpoint, RemainingWork: smaller.RemainingWork, Request: r})
	if err != nil || v.State != "ready" {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(nativeFinalStream())) }))
	defer server.Close()
	e := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	dispatch := func(ctx context.Context, input InvocationRequest) (string, error) {
		command := c
		command.Run = next.ID
		command.Selection = selected.ID
		command.Request = input
		command.ContextView = v.ID
		out, err := e.Dispatch(ctx, command)
		return out.Dispatch, err
	}
	result, err := NewAgentExecutor(s, nil, ReservationPort{}).ExecuteNative(ctx, LoopCommand{Lane: c.Lane, Run: next.ID, Progress: ProgressPolicy{Revision: "resumed", WindowSteps: 2}}, *v.Invocation, dispatch)
	if err != nil || result.Outcome != "completed" || result.Budget.Identity != parked.Budget.Identity || result.Budget.Steps != 2 || len(result.Budget.InvocationMeters) != 2 {
		t.Fatalf("cumulative authorized successor: %s %v", result.Outcome, err)
	}
}
