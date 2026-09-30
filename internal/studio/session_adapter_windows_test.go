package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// A deterministic adapter exercises a different protocol/provider without an
// OAuth grant, network identity, fake private payload, or hand-written ContextView.
type sessionFixtureAdapter struct{ store *Store }

func (a sessionFixtureAdapter) authorize(ctx context.Context, c InvocationContextCommand) error {
	_, route, _, err := a.store.invocationRouteMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return err
	}
	if route.Provider != "deterministic" || c.Request.Scope.Provider != route.Provider || c.Request.Scope.Model != route.Model || c.Request.Scope.Protocol != "fixture-blocks" || len(c.Request.Private) != 0 {
		return ErrConflict
	}
	return nil
}

func (a sessionFixtureAdapter) encode(_ context.Context, _ InvocationContextCommand, r InvocationRequest) (InvocationRequest, EncodedInvocation, []RetrievalObservation, error) {
	// This protocol uses ordered blocks, not Codex Responses input items. Portable
	// Tool receipts retain their original identity while private refs are absent.
	_, digest, err := CanonicalInvocationRequest(r)
	if err != nil {
		return r, EncodedInvocation{}, nil, err
	}
	body, err := json.Marshal(struct {
		Rules  []string
		Blocks []InvocationContent
	}{r.Instructions, r.Content})
	return r, EncodedInvocation{Body: body, CommonDigest: digest, WireDigest: sha256.Sum256(body)}, nil, err
}

func (a sessionFixtureAdapter) capacity(_ context.Context, _ *sql.Tx, _ InvocationRequest, wire EncodedInvocation) (ContextObservation, error) {
	o := ContextObservation{Policy: "fixture-byte-capacity", EnvelopeBytes: len(wire.Body), EstimatedInputTokens: len(wire.Body), ContextTokens: 100000, ReserveTokens: 1000, ReserveSource: "fixture"}
	if o.EstimatedInputTokens > o.ContextTokens-o.ReserveTokens {
		return o, ErrContextCapacity
	}
	return o, nil
}

func (a sessionFixtureAdapter) prepare(t *testing.T, m RunManifest) (ContextView, SelectionReceipt) {
	t.Helper()
	ctx := t.Context()
	history, err := a.store.sessionHistory(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%s-inv-1", m.ID)
	request := cloneInvocationRequest(*history.Invocation)
	request.ID, request.Session = id, m.Admission.Session
	request.Scope = InvocationScope{Provider: "deterministic", Principal: "local-fixture", Model: "fixture-model", Protocol: "fixture-blocks"}
	request.RouteRevision, request.CapabilityRevision = "fixture-catalog", "fixture-blocks"
	request.Private = nil
	request.Instructions = nil
	request.Content = append(request.Content, InvocationContent{ID: "alternate-input", Kind: "text", Role: "user", Text: "alternate provider input"})
	command := SelectionCommand{Lane: m.Admission.Lane, Run: m.ID, Invocation: id, Dispatch: id + "-http"}
	claim := originExecutionClaim(m.Admission.Origin.WorkExecution)
	selected := SelectionReceipt{ID: id + "-selection", Policy: RotationSnapshot{Provider: request.Scope.Provider, Mode: RotationContinuity}, Cursor: 1, Reason: "deterministic-fixture"}
	selected.Binding = CallBinding{Project: claim.Project, CommandID: selected.ID, RunID: claim.RunID, ClaimToken: claim.ClaimToken, Epoch: claim.Epoch, AgentRun: string(m.ID), Invocation: id, Dispatch: command.Dispatch, Route: SelectionRoute{Provider: request.Scope.Provider, Group: "local", Account: "local-fixture", Model: request.Scope.Model}}
	raw, _ := json.Marshal(command)
	if err = a.store.transaction(ctx, func(tx *sql.Tx) error { return saveInvocationSelectionTx(ctx, tx, command, raw, selected) }); err != nil {
		t.Fatal(err)
	}
	view, err := a.store.composeInvocationContext(ctx, InvocationContextCommand{Lane: m.Admission.Lane, Run: m.ID, Request: request, Mappings: history.Mappings, Checkpoint: "provider changed", RemainingWork: "continue same session"}, a)
	if err != nil || view.State != "ready" {
		t.Fatalf("alternate preparation: %s %v", view.State, err)
	}
	return view, selected
}

func (a sessionFixtureAdapter) dispatch(ctx context.Context, lane LaneRef, run AgentRunID, view ContextView, selected SelectionReceipt, request InvocationRequest) (string, error) {
	if !reflect.DeepEqual(request, *view.Invocation) {
		return "", ErrConflict
	}
	_, wire, _, err := a.encode(ctx, InvocationContextCommand{}, request)
	if err != nil {
		return "", err
	}
	out := DispatchEvidence{Dispatch: selected.Binding.Dispatch, Operation: CallOperation{OperationID: selected.ID, Binding: selected.Binding}, RequestDigest: wire.WireDigest, Binding: contextBinding(view), Context: view.Observation, Invocation: &InvocationDispatchEvidence{Request: request, CommonDigest: wire.CommonDigest}}
	if err = a.store.authorizeInvocationRequest(ctx, lane, run, request); err != nil {
		return "", err
	}
	err = a.store.loopTransaction(ctx, func(tx *sql.Tx) error { return saveInvocationIntentTx(ctx, tx, lane, run, out) })
	if err != nil {
		return "", err
	}
	events := fixtureSessionResponse(request.ID)
	if err = captureInvocationResponse(out.Invocation, events, nil); err != nil {
		return out.Dispatch, err
	}
	if err = a.store.saveDispatch(ctx, out); err != nil {
		return out.Dispatch, err
	}
	return out.Dispatch, nil
}

func fixtureSessionResponse(id string) []InvocationEvent {
	content := InvocationContent{ID: id + "/item/answer", Kind: "text", Role: "assistant", Text: `{"contract":"findings_and_verdict","summary":"alternate response","verdict":"pass","findings":[]}`}
	usage := InvocationUsage{Input: InvocationMeasure{Value: new(uint64(11)), Unit: "tokens", Inclusion: "total", Source: "fixture-transport"}, Output: InvocationMeasure{Value: new(uint64(5)), Unit: "tokens", Inclusion: "total", Source: "fixture-transport"}}
	terminal := InvocationTerminal{Reason: "completed", Delivery: "received", Effect: "ended", Evidence: "fixture-transport"}
	return []InvocationEvent{{Invocation: id, ID: id + "-start", Sequence: 0, Kind: "start"}, {Invocation: id, ID: id + "-content", Sequence: 1, Kind: "content", Content: &content}, {Invocation: id, ID: id + "-usage", Sequence: 2, Kind: "usage", Usage: &usage}, {Invocation: id, ID: id + "-terminal", Sequence: 3, Kind: "terminal", Terminal: &terminal}}
}

func sessionProviderAttempt(t *testing.T, s *Store, previous RunManifest, node string, crewJSON []byte) RunManifest {
	t.Helper()
	crew, err := CaptureCrewMaterial(crewJSON, sha256.Sum256(crewJSON))
	if err != nil {
		t.Fatal(err)
	}
	origin := previous.Admission.Origin
	request := *origin.WorkExecution
	request.RunID = node
	request.ContextSourceRun = previous.Admission.Origin.WorkExecution.RunID
	origin.WorkExecution = &request
	budget := previous.Admission.Budget
	budget.PreviousRun = previous.ID
	next, err := admitSessionFixture(s, t.Context(), AdmissionCommand{Lane: previous.Admission.Lane, Origin: origin, Crew: crew, Execution: previous.Admission.Execution, ContextView: previous.Admission.ContextView, Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestSessionCodexAlternateCodexUsesCommonLedgerAndSettlement(t *testing.T) {
	s, command, _ := privateReplayFixture(t)
	first, err := s.Manifest(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	var crew map[string]json.RawMessage
	if err = json.Unmarshal(first.Admission.Crew, &crew); err != nil {
		t.Fatal(err)
	}
	crew["Route"] = json.RawMessage(`{"Provider":"deterministic","Model":"fixture-model","Protocol":"fixture-blocks","Effort":"high","Tier":"priority","RequiredCapabilities":["text","tool_call"]}`)
	alternateCrew, _ := json.Marshal(crew)
	second := sessionProviderAttempt(t, s, first, "alternate-provider", alternateCrew)
	view, result := executeAlternateSession(t, s, second)
	reopened := reopenAlternateSession(t, s, second, view, result)
	third := sessionProviderAttempt(t, reopened, second, "return-to-codex", first.Admission.Crew)
	if first.Admission.Session != second.Admission.Session || second.Admission.Session != third.Admission.Session {
		t.Fatal("provider change replaced logical Session")
	}
	assertReturnToCodex(t, reopened, third, view)
}

func executeAlternateSession(t *testing.T, s *Store, second RunManifest) (ContextView, LoopResult) {
	t.Helper()
	adapter := sessionFixtureAdapter{s}
	view, selected := adapter.prepare(t, second)
	original, err := s.sessionHistory(t.Context(), second)
	if err != nil || !reflect.DeepEqual(original.Invocation.Content, view.Invocation.Content[:len(original.Invocation.Content)]) || len(view.Invocation.Private) != 0 {
		t.Fatal("portable history or private isolation", err)
	}
	result, err := NewAgentExecutor(s).ExecutePreparedRun(t.Context(), LoopCommand{Lane: second.Admission.Lane, Run: second.ID, Progress: ProgressPolicy{Revision: "alternate", WindowSteps: 10}}, *view.Invocation, func(ctx context.Context, r InvocationRequest) (string, error) {
		id, err := adapter.dispatch(ctx, second.Admission.Lane, second.ID, view, selected, r)
		return id, err
	})
	if err != nil || result.Outcome != "completed" {
		t.Fatalf("alternate loop: %s %v", result.Outcome, err)
	}
	evidence, err := s.DispatchEvidence(t.Context(), second.Admission.Lane, second.ID, result.Dispatches[0])
	if err != nil || evidence.OAuth != nil || evidence.Invocation.Request.Scope.Provider != "deterministic" {
		t.Fatal("alternate fabricated OAuth", err)
	}
	operation, err := s.CallOperationEvidence(t.Context(), second.Admission.Lane, second.ID, result.Dispatches[0])
	if err != nil || operation.Outcome != "terminated" || operation.Usage == nil || *operation.Usage.Input.Value != 11 {
		t.Fatalf("common accounting: %#v %v", operation, err)
	}
	return view, result
}

func reopenAlternateSession(t *testing.T, s *Store, second RunManifest, view ContextView, result LoopResult) *Store {
	t.Helper()
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := reopened.ContextHead(t.Context(), second.Admission.Lane, second.ID)
	if err != nil || !reflect.DeepEqual(restored, view) {
		t.Fatal("prepared alternate invocation changed after reopen", err)
	}
	replay, err := NewAgentExecutor(reopened).ExecutePreparedRun(t.Context(), LoopCommand{Lane: second.Admission.Lane, Run: second.ID, Progress: ProgressPolicy{Revision: "alternate", WindowSteps: 10}}, *restored.Invocation, func(context.Context, InvocationRequest) (string, error) {
		t.Fatal("settled invocation redispatched after reopen")
		return "", nil
	})
	if err != nil || replay.OutputDigest != result.OutputDigest {
		t.Fatal("settled alternate response replay", err)
	}
	return reopened
}

func assertReturnToCodex(t *testing.T, s *Store, third RunManifest, view ContextView) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Error(readErr)
		}
		for _, text := range []string{"synthetic-private", "alternate provider input", "alternate response"} {
			if !strings.Contains(string(body), text) {
				t.Errorf("returning Codex lost %q", text)
			}
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	final, err := NewAgentExecutor(s).ExecuteCodex(t.Context(), LoopCommand{Lane: third.Admission.Lane, Run: third.ID, Progress: ProgressPolicy{Revision: "return", WindowSteps: 10}}, executor)
	if err != nil || final.Outcome != "completed" || calls != 1 {
		t.Fatalf("returning Codex: %s calls=%d err=%v", final.Outcome, calls, err)
	}
	delivered, err := s.DispatchEvidence(t.Context(), third.Admission.Lane, third.ID, final.Dispatches[0])
	if err != nil || !reflect.DeepEqual(view.Invocation.Content, delivered.Invocation.Request.Content[:len(view.Invocation.Content)]) {
		t.Fatal("returning provider rewrote delivered prefix", err)
	}
	var seen int
	for _, meter := range final.Budget.InvocationMeters {
		if meter.Invocation == view.Invocation.ID {
			seen++
		}
	}
	if seen != 1 {
		t.Fatal("alternate usage was dropped or counted twice", seen)
	}
}
