package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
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

func TestCodexLaterTurnCapacityParksBeforeSecondHTTPIntent(t *testing.T) {
	f := runLaterTurnCapacityFixture(t)
	assertLaterTurnCapacityResult(t, f)
	assertLaterTurnCapacityHead(t, f)
	assertLaterTurnCapacityReplay(t, f)
}

type laterTurnCapacityFixture struct {
	store                    *Store
	command                  CodexDispatchCommand
	port                     ReservationPort
	http                     *CodexExecutor
	result                   LoopResult
	calls, noSendSettlements *int
}

func runLaterTurnCapacityFixture(t *testing.T) laterTurnCapacityFixture {
	t.Helper()
	s, c, port := productionRouteSetup(t, false)
	accounts, err := s.RoleAccounts(t.Context())
	if err != nil || len(accounts.Accounts) != 1 {
		t.Fatal("account catalog", err)
	}
	var catalog CatalogObservation
	if err = s.readObservation(t.Context(), "catalog", accounts.Accounts[0].CatalogRevision, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Revision, catalog.ObservedAt = "later-turn-small-context", time.Now()
	window := int64(128)
	catalog.Models[0].Context = &CatalogContext{Window: &window}
	calls, noSendSettlements := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if err := s.recordCatalog(t.Context(), catalog); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, codecStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error { return nil },
		Settle: func(_ context.Context, _ ReservationResult, out DispatchEvidence) error {
			if out.OAuth.NoDispatch {
				noSendSettlements++
			}
			return nil
		},
	})
	httpExecutor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "later-capacity", WindowSteps: 10}}
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, httpExecutor)
	if err != nil {
		t.Fatal(err)
	}
	return laterTurnCapacityFixture{s, c, port, httpExecutor, result, &calls, &noSendSettlements}
}

func assertLaterTurnCapacityResult(t *testing.T, f laterTurnCapacityFixture) {
	t.Helper()
	result := f.result
	if result.Outcome != string(ContextCapacityExceeded) || result.Budget == nil || !result.Budget.Resumable {
		t.Fatalf("later capacity park: outcome=%s budget=%+v", result.Outcome, result.Budget)
	}
	if *f.calls != 1 || *f.noSendSettlements != 1 || result.Budget.Steps != 1 || len(result.Budget.InvocationMeters) != 1 {
		t.Fatal("unexpected second transport or accounting", *f.calls, *f.noSendSettlements, result.Budget)
	}
	if result.Progress.Action != "suspend" || result.Progress.Signal != string(ContextCapacityExceeded) || result.Progress.ContextView != result.ContextView {
		t.Fatal("missing park progress evidence", result.Progress)
	}
}

func assertLaterTurnCapacityHead(t *testing.T, f laterTurnCapacityFixture) {
	t.Helper()
	head, err := f.store.ContextHead(t.Context(), f.command.Lane, f.command.Run)
	if err != nil || head.ID != f.result.ContextView || head.State != "parked" || head.Reason != string(ContextCapacityExceeded) || head.Rejected == nil {
		t.Fatal("missing current rejected view", head.ID, f.result.ContextView, head.State, head.Reason, err)
	}
	previous, err := f.store.ContextView(t.Context(), f.command.Lane, f.command.Run, head.Previous)
	previousHistory, headHistory := contextParkHistory(previous.Invocation), contextParkHistory(head.Invocation)
	if err != nil || len(previousHistory) >= len(headHistory) || !reflect.DeepEqual(previousHistory, headHistory[:len(previousHistory)]) {
		t.Fatal("capacity park rewrote prior history", err)
	}
	var intents int
	if err = f.store.db.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE run_id=?`, f.command.Run).Scan(&intents); err != nil || intents != 1 {
		t.Fatal("rejected turn wrote HTTP intent", intents, err)
	}
}

func contextParkHistory(request *InvocationRequest) []InvocationContent {
	if request == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(request.Content), func(item InvocationContent) bool {
		return item.ID == activeWorkContentID || item.ID == OwnerBriefingContentID || item.ID == contextTrailContentID || item.ID == contextArchiveContentID || item.Kind == InvocationContentRetrieval
	})
}

func assertLaterTurnCapacityReplay(t *testing.T, f laterTurnCapacityFixture) {
	t.Helper()
	reopened, err := OpenStore(t.Context(), f.store.db)
	if err != nil {
		t.Fatal(err)
	}
	f.http.store = reopened
	command := LoopCommand{Lane: f.command.Lane, Run: f.command.Run, Progress: ProgressPolicy{Revision: "later-capacity", WindowSteps: 10}}
	replay, err := NewAgentExecutor(reopened, f.port).ExecuteCodex(t.Context(), command, f.http)
	if err != nil || !reflect.DeepEqual(replay, f.result) || *f.calls != 1 {
		t.Fatal("reopen replay changed park or sent HTTP", *f.calls, err)
	}
}

func runContextGrowthFixture(t *testing.T, settlementError error, batch ...int) (*Store, CodexDispatchCommand, *CodexExecutor, LoopResult, int, error) {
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
	body := codecStream()
	if len(batch) > 0 {
		body = codexMultiReadStream(batch[0])
	}
	if _, err := DecodeCodexInvocation(c.Request, []byte(body)); err != nil {
		t.Fatal("invalid synthetic stream", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		calls++
		w.Write([]byte(body))
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, _ ReservationResult, out DispatchEvidence) error {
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
	a := NewAgentExecutor(s, ReservationPort{})
	result, err := a.ExecutePreparedRun(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "growth", WindowSteps: 2}}, c.Request, dispatch)
	return s, c, executor, result, calls, err
}

func codexMultiReadStream(count int) string {
	events := []any{map[string]any{"type": "response.created", "response": map[string]any{"id": "batch-response", "status": "in_progress"}}}
	var items []any
	for i := range count {
		id, call := fmt.Sprintf("item-%d", i), fmt.Sprintf("call-%d", i)
		added := map[string]any{"id": id, "type": "function_call", "call_id": call, "name": "workspace_read", "arguments": ""}
		done := map[string]any{"id": id, "type": "function_call", "status": "completed", "call_id": call, "name": "workspace_read", "arguments": `{"path":"x"}`}
		events = append(events, map[string]any{"type": "response.output_item.added", "output_index": i, "item": added}, map[string]any{"type": "response.output_item.done", "output_index": i, "item": done})
		items = append(items, done)
	}
	events = append(events, map[string]any{"type": "response.completed", "response": map[string]any{"id": "batch-response", "status": "completed", "output": items, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}})
	var text strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&text, "data: %s\n\n", raw)
	}
	return text.String()
}

func TestCodexEncodedBatchCapacityPark(t *testing.T) {
	for _, batch := range []int{20, 24} {
		t.Run(fmt.Sprint(batch), func(t *testing.T) {
			s, c, _, result, calls, err := runContextGrowthFixture(t, nil, batch)
			if err != nil || result.Outcome != string(ContextCapacityExceeded) {
				t.Fatal("encoder rejection not controlled", result.Outcome, err)
			}
			v, err := s.ContextHead(context.Background(), c.Lane, c.Run)
			if err != nil || v.Rejected == nil || v.Observation.EnvelopeBytes <= MaxCodexWireBytes {
				t.Fatal("missing encoded-size evidence", err)
			}
			if calls != 1 || result.Budget.Steps != 1 || len(result.Calls) != batch {
				t.Fatal("batch consumed incorrectly")
			}
			if batch == 24 && v.InvocationRef == nil {
				t.Fatal("large exact rejection was not externalized")
			}
			assertContextParkRecovery(t, s, c, result)
		})
	}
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
	a := NewAgentExecutor(s, ReservationPort{})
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
	setTestSettlement(executor, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
	if err = executor.SettleContextPark(ctx, c.Lane, c.Run, v.ID); err != nil {
		t.Fatal(err)
	}
	a = NewAgentExecutor(s, ReservationPort{})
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

func TestInvocationContextParkRequiresDurableProof(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	r := LoopResult{Outcome: "interrupted"}
	err := NewAgentExecutor(s, ReservationPort{}).parkInvocationContext(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run}, c.Request, ErrContextCapacity, &r)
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
	assertRejectedEncoding(t, v, resume.Mappings)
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

func assertRejectedEncoding(t *testing.T, v ContextView, mappings []NativeCallMapping) {
	t.Helper()
	wire, err := EncodeCodexInvocation(*v.Invocation, mappings, nil)
	oversized := v.Observation.EnvelopeBytes > MaxCodexWireBytes
	if (err != nil) != oversized {
		t.Fatal("encoder bound changed on readback", err)
	}
	if oversized && !errors.Is(err, ErrContextCapacity) {
		t.Fatal("unexpected encoding rejection", err)
	}
	if wire.WireDigest != v.EnvelopeDigest || wire.CommonDigest != *v.CommonDigest {
		t.Fatal("rejected request/digests lost on reopen")
	}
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
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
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
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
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
	result, err := NewAgentExecutor(s, ReservationPort{}).ExecutePreparedRun(ctx, LoopCommand{Lane: c.Lane, Run: next.ID, Progress: ProgressPolicy{Revision: "resumed", WindowSteps: 2}}, *v.Invocation, dispatch)
	if err != nil || result.Outcome != "completed" || result.Budget.Identity != parked.Budget.Identity || result.Budget.Steps != 2 || len(result.Budget.InvocationMeters) != 2 {
		t.Fatalf("cumulative authorized successor: %s %v", result.Outcome, err)
	}
}
