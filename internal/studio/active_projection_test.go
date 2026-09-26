package studio

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestActiveInvocationProjection(t *testing.T) {
	f := newActiveProjectionFixture(t, true)
	projected, observation, err := projectActiveInvocation(f.original, f.run, f.sources)
	if err != nil {
		t.Fatal(err)
	}
	assertProjectedToolResult(t, projected.Content[len(projected.Content)-1].Result, f)
	assertProjectionObservation(t, observation, len(f.original.Content), len(projected.Content))
	assertProjectionDeterministic(t, projected, f, observation)
}

func assertProjectedToolResult(t *testing.T, got *InvocationToolResult, f activeProjectionFixture) {
	t.Helper()
	if len(got.Output) != activeProjectionExcerptBytes || strings.Contains(got.Output, "retired-canary") {
		t.Fatal("large settled body was not bounded")
	}
	p := got.Projection
	if p == nil || p.OriginRun != f.run || p.OutputDigest != f.sources[f.call.ID].OutputDigest || p.OriginalSize != uint64(len(f.body)) || !p.Truncated || p.Visibility != InvocationSourceExactOpen || p.ExactOpen == "" {
		t.Fatal("projection lost source identity", p)
	}
}

func assertProjectionObservation(t *testing.T, observation ContextObservation, beforeItems, afterItems int) {
	t.Helper()
	if observation.PreProjectionPublicItems != beforeItems || observation.ProjectedPublicItems != afterItems || observation.PreProjectionPublicBytes <= observation.ProjectedPublicBytes || observation.ProjectionSource == "" {
		t.Fatal("projection dimensions were not recorded separately", observation)
	}
}

func assertProjectionDeterministic(t *testing.T, projected InvocationRequest, f activeProjectionFixture, observation ContextObservation) {
	t.Helper()
	again, againObservation, err := projectActiveInvocation(projected, f.run, f.sources)
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := CanonicalInvocationRequest(projected)
	b, _, _ := CanonicalInvocationRequest(again)
	if !bytes.Equal(a, b) || againObservation.PreProjectionPublicBytes != observation.ProjectedPublicBytes || againObservation.ProjectedPublicBytes != observation.ProjectedPublicBytes {
		t.Fatal("projection is not deterministic")
	}
}

func TestActiveInvocationProjectionAcceptsTruncatedToolResult(t *testing.T) {
	run := AgentRunID("run-origin")
	body := []byte(strings.Repeat("a", MaxToolOutputBytes) + "durable-tail")
	visible := body[:MaxToolOutputBytes]
	request := invocationFixture()
	call := InvocationToolCall{ID: "call-truncated", Invocation: request.ID, Name: "workspace.read", Arguments: []byte(`{"path":"large"}`)}
	result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(visible), Source: call.ID, EffectReceipt: "tool/call-truncated/receipt", Size: uint64(len(body)), Truncated: true}
	request.Content = append(request.Content,
		InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call},
		InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result},
	)
	sources := map[string]InvocationProjectionSource{call.ID: {OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), PublicDigest: sha256.Sum256(visible), OriginalSize: uint64(len(body)), ExactOpen: true}}
	projected, _, err := projectActiveInvocation(request, run, sources)
	if err != nil {
		t.Fatal("truncated durable Tool result was not projected", err)
	}
	got := projected.Content[len(projected.Content)-1].Result
	if len(got.Output) != activeProjectionExcerptBytes || got.Projection == nil || got.Projection.OutputDigest != sha256.Sum256(body) {
		t.Fatal("truncated Tool result lost its bounded projection or full durable digest")
	}
}

func TestActiveInvocationProjectionRejectsTampering(t *testing.T) {
	f := newActiveProjectionFixture(t, true)
	projected, observation, err := projectActiveInvocation(f.original, f.run, f.sources)
	if err != nil {
		t.Fatal(err)
	}
	bad := cloneProjectionResult(projected)
	bad.Content[len(bad.Content)-1].Result.Projection.OutputDigest = sha256.Sum256([]byte("wrong body"))
	assertProjectionRejected(t, f.original, bad, f.run, f.sources, observation, "wrong output digest accepted")
	bad = cloneProjectionResult(projected)
	bad.Content[len(bad.Content)-1].Result.Projection.VisibleDigest = sha256.Sum256([]byte("wrong prefix"))
	assertProjectionRejected(t, f.original, bad, f.run, f.sources, observation, "wrong visible digest accepted")
	bad = cloneProjectionResult(projected)
	bad.Content[len(bad.Content)-1].Result.Projection.OriginRun = "caller-run"
	assertProjectionRejected(t, f.original, bad, f.run, f.sources, observation, "caller-created origin Run accepted")
	bad = cloneProjectionResult(projected)
	bad.Content[len(bad.Content)-2], bad.Content[len(bad.Content)-1] = bad.Content[len(bad.Content)-1], bad.Content[len(bad.Content)-2]
	assertProjectionRejected(t, f.original, bad, f.run, f.sources, observation, "call/result order change accepted")
}

func TestActiveInvocationProjectionKeepsInlineEvidence(t *testing.T) {
	f := newActiveProjectionFixture(t, false)
	got, _, err := projectActiveInvocation(f.original, f.run, f.sources)
	if err != nil {
		t.Fatal(err)
	}
	result := got.Content[len(got.Content)-1].Result
	projection := result.Projection
	if projection.Visibility != InvocationSourceInline || projection.ExactOpen != "" || result.Output == "" {
		t.Fatal("inline-only consumer received unusable source projection", projection)
	}
}

type activeProjectionFixture struct {
	run      AgentRunID
	body     []byte
	call     InvocationToolCall
	original InvocationRequest
	sources  map[string]InvocationProjectionSource
}

func newActiveProjectionFixture(t *testing.T, exactOpen bool) activeProjectionFixture {
	t.Helper()
	run := AgentRunID("run-origin")
	body := []byte(strings.Repeat("a", activeProjectionExcerptBytes) + "retired-canary")
	original := invocationFixture()
	call := InvocationToolCall{ID: "call-large", Invocation: original.ID, Name: "workspace.read", Arguments: []byte(`{"path":"large"}`)}
	result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(body), Source: call.ID, EffectReceipt: "tool/call-large/receipt", Size: uint64(len(body))}
	original.Content = append(original.Content, InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call}, InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result})
	source := InvocationProjectionSource{OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), PublicDigest: sha256.Sum256(body), OriginalSize: uint64(len(body)), ExactOpen: exactOpen}
	return activeProjectionFixture{run, body, call, original, map[string]InvocationProjectionSource{call.ID: source}}
}

func cloneProjectionResult(request InvocationRequest) InvocationRequest {
	request.Content = append([]InvocationContent(nil), request.Content...)
	result := *request.Content[len(request.Content)-1].Result
	projection := *result.Projection
	result.Projection = &projection
	request.Content[len(request.Content)-1].Result = &result
	return request
}

func assertProjectionRejected(t *testing.T, original, projected InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource, observation ContextObservation, message string) {
	t.Helper()
	if validateActiveInvocationProjection(original, projected, run, sources, observation) == nil {
		t.Fatal(message)
	}
}

func TestInvocationProjectionPreservesUnresolved(t *testing.T) {
	run, request, results, sources, body := unresolvedProjectionFixture()
	projected, _, err := projectActiveInvocation(request, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	assertProjectionGroupState(t, projected.Content, body, true)
	for i := range results {
		results[i].Status = ToolSucceeded
	}
	completed, _, err := projectActiveInvocation(request, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	assertProjectionGroupState(t, completed.Content, body, false)
}

func unresolvedProjectionFixture() (AgentRunID, InvocationRequest, []InvocationToolResult, map[string]InvocationProjectionSource, string) {
	run := AgentRunID("run-origin")
	request := invocationFixture()
	body := strings.Repeat("unresolved", activeProjectionExcerptBytes)
	calls := []InvocationToolCall{{ID: "call-a", Invocation: request.ID, Name: "workspace.read", Arguments: []byte(`{"path":"a"}`)}, {ID: "call-b", Invocation: request.ID, Name: "process.run", Arguments: []byte(`{"command":"b"}`)}}
	results := []InvocationToolResult{{Call: calls[0].ID, Invocation: request.ID, Status: ToolSucceeded, Output: body, Source: calls[0].ID, EffectReceipt: "receipt-a", Size: uint64(len(body))}, {Call: calls[1].ID, Invocation: request.ID, Status: ToolEffectUnknown, Output: body, Source: calls[1].ID, EffectReceipt: "receipt-b", Size: uint64(len(body))}}
	sources := map[string]InvocationProjectionSource{}
	for i := range calls {
		request.Content = append(request.Content, InvocationContent{ID: calls[i].ID, Kind: "tool_call", Role: "assistant", Call: &calls[i]})
	}
	for i := range results {
		request.Content = append(request.Content, InvocationContent{ID: calls[i].ID + "-result", Kind: "tool_result", Role: "tool", Result: &results[i]})
		sources[calls[i].ID] = InvocationProjectionSource{OriginRun: run, Invocation: request.ID, Call: calls[i].ID, Receipt: results[i].EffectReceipt, OutputDigest: sha256.Sum256([]byte(body)), PublicDigest: sha256.Sum256([]byte(body)), OriginalSize: uint64(len(body)), ExactOpen: true}
	}
	return run, request, results, sources, body
}

func assertProjectionGroupState(t *testing.T, content []InvocationContent, body string, unresolved bool) {
	t.Helper()
	for _, item := range content {
		if item.Result == nil {
			continue
		}
		preserved := item.Result.Output == body && item.Result.Projection == nil
		if preserved != unresolved {
			t.Fatal("response-level group crossed the bounded history boundary non-atomically")
		}
	}
}

func TestActiveHistoryAppendStable(t *testing.T) {
	run := AgentRunID("run-origin")
	r := invocationFixture()
	sources := map[string]InvocationProjectionSource{}
	for turn := range 40 {
		name := []string{"workspace.read", "workspace.search", "process.test"}[turn%3]
		priorHistory := append([]InvocationContent(nil), r.Content...)
		body := []byte(strings.Repeat(fmt.Sprintf("turn-%d-", turn), activeProjectionExcerptBytes) + "retired-canary")
		call := InvocationToolCall{ID: fmt.Sprintf("call-%d", turn), Invocation: fmt.Sprintf("response-%d", turn), Name: name, Arguments: []byte(`{}`)}
		result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(body), Source: call.ID, EffectReceipt: "receipt-" + call.ID, Size: uint64(len(body))}
		r.Content = append(r.Content,
			InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call},
			InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result},
		)
		sources[call.ID] = InvocationProjectionSource{OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), PublicDigest: sha256.Sum256(body), OriginalSize: uint64(len(body)), ExactOpen: true}
		projected, _, err := projectActiveInvocation(r, run, sources)
		if err != nil {
			t.Fatal(err)
		}
		if len(projected.Content) != len(priorHistory)+2 || !reflect.DeepEqual(projected.Content[:len(priorHistory)], priorHistory) {
			t.Fatalf("turn %d rewrote, reordered, or retired existing append-only H", turn)
		}
		for _, item := range projected.Content {
			if item.Result != nil && strings.Contains(item.Result.Output, "retired-canary") {
				t.Fatalf("turn %d retained a settled full body", turn)
			}
		}
		r = projected
	}
}

func TestDynamicContextDoesNotAccumulate(t *testing.T) {
	r := invocationFixture()
	r.Scope.Provider, r.Scope.Protocol = "openai", CodexProtocol
	r.CapabilityRevision, r.Effort = CodexProtocol, "medium"
	stable := append([]InvocationContent(nil), r.Content...)
	var previous CodexEncodedInvocation
	for _, decision := range []string{"current-one", "current-two", "current-three"} {
		state := emptyActiveWorkState()
		state.Decisions = []ActiveWorkDecision{{ID: "current", Value: decision}}
		work := ActiveWork{Revision: strings.Repeat("a", 64), State: state}
		work.Digest, _ = activeWorkDigest(work.State)
		if err := protectActiveWork(&r, &work); err != nil {
			t.Fatal(err)
		}
		if len(r.Content) != len(stable)+1 || !reflect.DeepEqual(r.Content[:len(stable)], stable) {
			t.Fatal("P/B/H changed while per-invocation D was replaced")
		}
		want, err := activeWorkContext(&work)
		if err != nil || !reflect.DeepEqual(r.Content[len(r.Content)-1], want) {
			t.Fatal("D did not contain exactly the current ActiveWork", err)
		}
		wire, err := EncodeCodexInvocation(r, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if previous.Body != nil {
			assertDynamicEnvelopeSuffix(t, previous.Body, wire.Body)
		}
		previous = wire
	}
}

func assertDynamicEnvelopeSuffix(t *testing.T, before, after []byte) {
	t.Helper()
	left, right := bytes.Index(before, []byte("active_work")), bytes.Index(after, []byte("active_work"))
	if left < 0 || right < 0 || !bytes.Equal(before[:left], after[:right]) {
		t.Fatal("D replacement changed encoded P/B/H prefix bytes")
	}
}
