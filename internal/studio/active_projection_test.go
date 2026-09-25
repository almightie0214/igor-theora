package studio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const testActiveProjectionDynamicBytes = 64 * 1024

func TestActiveInvocationProjection(t *testing.T) {
	run := AgentRunID("run-origin")
	body := []byte(strings.Repeat("a", activeProjectionExcerptBytes) + "retired-canary")
	original := invocationFixture()
	call := InvocationToolCall{ID: "call-large", Invocation: original.ID, Name: "workspace.read", Arguments: []byte(`{"path":"large"}`)}
	result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(body), Source: call.ID, EffectReceipt: "tool/call-large/receipt", Size: uint64(len(body))}
	original.Content = append(original.Content,
		InvocationContent{ID: "call-large", Kind: "tool_call", Role: "assistant", Call: &call},
		InvocationContent{ID: "call-large-result", Kind: "tool_result", Role: "tool", Result: &result},
	)
	sources := map[string]InvocationProjectionSource{
		call.ID: {OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), OriginalSize: uint64(len(body)), ExactOpen: true},
	}

	projected, observation, err := projectActiveInvocation(original, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	got := projected.Content[len(projected.Content)-1].Result
	if len(got.Output) != activeProjectionExcerptBytes || strings.Contains(got.Output, "retired-canary") {
		t.Fatal("large settled body was not bounded")
	}
	if got.Projection == nil || got.Projection.OriginRun != run || got.Projection.OutputDigest != sources[call.ID].OutputDigest || got.Projection.OriginalSize != uint64(len(body)) || !got.Projection.Truncated || got.Projection.Visibility != InvocationSourceExactOpen || got.Projection.ExactOpen == "" {
		t.Fatal("projection lost source identity", got.Projection)
	}
	if observation.PreProjectionPublicItems != len(original.Content) || observation.ProjectedPublicItems != len(projected.Content) || observation.PreProjectionPublicBytes <= observation.ProjectedPublicBytes || observation.ProjectionSource == "" {
		t.Fatal("projection dimensions were not recorded separately", observation)
	}
	if err = validateActiveInvocationProjection(original, projected, run, observation); err != nil {
		t.Fatal(err)
	}

	again, againObservation, err := projectActiveInvocation(projected, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := CanonicalInvocationRequest(projected)
	b, _, _ := CanonicalInvocationRequest(again)
	if !bytes.Equal(a, b) || !reflect.DeepEqual(observation, againObservation) {
		t.Fatal("projection is not deterministic")
	}

	t.Run("rejects malformed or caller-created source identity", func(t *testing.T) {
		bad := projected
		bad.Content = append([]InvocationContent(nil), projected.Content...)
		badResult := *projected.Content[len(projected.Content)-1].Result
		badProjection := *badResult.Projection
		badResult.Projection = &badProjection
		bad.Content[len(bad.Content)-1].Result = &badResult

		badProjection.OutputDigest = sha256.Sum256([]byte("wrong body"))
		if validateActiveInvocationProjection(original, bad, run, observation) == nil {
			t.Fatal("wrong output digest accepted")
		}
		badProjection.OutputDigest = sources[call.ID].OutputDigest
		badProjection.OriginRun = "caller-run"
		if validateActiveInvocationProjection(original, bad, run, observation) == nil {
			t.Fatal("caller-created origin Run accepted")
		}
		badProjection.OriginRun = run
		bad.Content[len(bad.Content)-2], bad.Content[len(bad.Content)-1] = bad.Content[len(bad.Content)-1], bad.Content[len(bad.Content)-2]
		if validateActiveInvocationProjection(original, bad, run, observation) == nil {
			t.Fatal("call/result order change accepted")
		}
	})

	t.Run("keeps bounded inline evidence without a dead locator", func(t *testing.T) {
		inlineSources := map[string]InvocationProjectionSource{call.ID: sources[call.ID]}
		inline := inlineSources[call.ID]
		inline.ExactOpen = false
		inlineSources[call.ID] = inline
		got, _, err := projectActiveInvocation(original, run, inlineSources)
		if err != nil {
			t.Fatal(err)
		}
		projection := got.Content[len(got.Content)-1].Result.Projection
		if projection.Visibility != InvocationSourceInline || projection.ExactOpen != "" || got.Content[len(got.Content)-1].Result.Output == "" {
			t.Fatal("inline-only consumer received unusable source projection", projection)
		}
	})
}

func TestInvocationProjectionPreservesUnresolved(t *testing.T) {
	run := AgentRunID("run-origin")
	r := invocationFixture()
	body := strings.Repeat("unresolved", activeProjectionExcerptBytes)
	calls := []InvocationToolCall{
		{ID: "call-a", Invocation: r.ID, Name: "workspace.read", Arguments: []byte(`{"path":"a"}`)},
		{ID: "call-b", Invocation: r.ID, Name: "process.run", Arguments: []byte(`{"command":"b"}`)},
	}
	results := []InvocationToolResult{
		{Call: calls[0].ID, Invocation: r.ID, Status: ToolSucceeded, Output: body, Source: calls[0].ID, EffectReceipt: "receipt-a", Size: uint64(len(body))},
		{Call: calls[1].ID, Invocation: r.ID, Status: ToolEffectUnknown, Output: body, Source: calls[1].ID, EffectReceipt: "receipt-b", Size: uint64(len(body))},
	}
	for i := range calls {
		r.Content = append(r.Content, InvocationContent{ID: calls[i].ID, Kind: "tool_call", Role: "assistant", Call: &calls[i]})
	}
	for i := range results {
		r.Content = append(r.Content, InvocationContent{ID: calls[i].ID + "-result", Kind: "tool_result", Role: "tool", Result: &results[i]})
	}
	sources := map[string]InvocationProjectionSource{}
	for i := range results {
		sources[calls[i].ID] = InvocationProjectionSource{OriginRun: run, Invocation: r.ID, Call: calls[i].ID, Receipt: results[i].EffectReceipt, OutputDigest: sha256.Sum256([]byte(body)), OriginalSize: uint64(len(body)), ExactOpen: true}
	}

	projected, _, err := projectActiveInvocation(r, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range projected.Content {
		if item.Result != nil && (item.Result.Output != body || item.Result.Projection != nil) {
			t.Fatal("unresolved response-level group was split or retired")
		}
	}
}

func TestActiveProjectionMultiTurnRetiresSettledBodies(t *testing.T) {
	run := AgentRunID("run-origin")
	r := invocationFixture()
	sources := map[string]InvocationProjectionSource{}
	for turn, name := range []string{"workspace.read", "workspace.search", "process.test"} {
		body := []byte(strings.Repeat(fmt.Sprintf("turn-%d-", turn), activeProjectionExcerptBytes) + "retired-canary")
		call := InvocationToolCall{ID: fmt.Sprintf("call-%d", turn), Invocation: fmt.Sprintf("response-%d", turn), Name: name, Arguments: []byte(`{}`)}
		result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(body), Source: call.ID, EffectReceipt: "receipt-" + call.ID, Size: uint64(len(body))}
		r.Content = append(r.Content,
			InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call},
			InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result},
		)
		sources[call.ID] = InvocationProjectionSource{OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), OriginalSize: uint64(len(body)), ExactOpen: true}
		var err error
		r, _, err = projectActiveInvocation(r, run, sources)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range r.Content {
			if item.Result != nil && strings.Contains(item.Result.Output, "retired-canary") {
				t.Fatalf("turn %d retained a settled full body", turn)
			}
		}
	}
}

func TestActiveProjectionPlateaus(t *testing.T) {
	run := AgentRunID("run-origin")
	r := invocationFixture()
	sources := map[string]InvocationProjectionSource{}
	for group := range 100 {
		body := []byte(strings.Repeat(fmt.Sprintf("group-%03d-", group), activeProjectionExcerptBytes))
		call := InvocationToolCall{ID: fmt.Sprintf("call-%03d", group), Invocation: fmt.Sprintf("response-%03d", group), Name: "workspace.read", Arguments: []byte(`{}`)}
		result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: string(body), Source: call.ID, EffectReceipt: "receipt-" + call.ID, Size: uint64(len(body))}
		r.Content = append(r.Content,
			InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call},
			InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result},
		)
		sources[call.ID] = InvocationProjectionSource{OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256(body), OriginalSize: uint64(len(body)), ExactOpen: true}
	}
	required := sources["call-000"]
	work := ActiveWork{State: ActiveWorkUpdate{Decisions: []string{"keep the oldest cited evidence"}, RequiredSources: []ActiveWorkSource{{OriginRun: run, Invocation: required.Invocation, Call: required.Call, Receipt: required.Receipt, OutputDigest: fmt.Sprintf("%x", required.OutputDigest), OriginalSize: required.OriginalSize}}}}
	work.Digest, _ = activeWorkDigest(work.State)
	if err := protectActiveWork(&r, &work); err != nil {
		t.Fatal(err)
	}
	r.Content = append(r.Content, InvocationContent{ID: "lane-message-7", Kind: "text", Role: "user", Text: "operator note"})

	projected, observation, err := projectActiveInvocation(r, run, sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.Content) >= len(r.Content) || observation.ProjectedPublicBytes > testActiveProjectionDynamicBytes {
		t.Fatalf("projection did not plateau: items=%d/%d bytes=%d", len(projected.Content), len(r.Content), observation.ProjectedPublicBytes)
	}
	for _, id := range []string{"call-000", "call-099"} {
		if !invocationContentHasCall(projected.Content, id) {
			t.Fatalf("required group %s retired", id)
		}
	}
	if invocationContentHasCall(projected.Content, "call-001") {
		t.Fatal("oldest unreferenced settled group retained")
	}
	if countInvocationContentID(projected.Content, "lane-message-7") != 1 {
		t.Fatal("operator note was lost or duplicated")
	}
	again, againObservation, err := projectActiveInvocation(projected, run, sources)
	if err != nil || !reflect.DeepEqual(projected, again) || observation.ProjectedPublicItems != againObservation.ProjectedPublicItems || observation.ProjectedPublicBytes != againObservation.ProjectedPublicBytes {
		t.Fatal("repeated composition changed the projection", err)
	}
}

func TestActiveProjectionParksWhenUnresolvedExceedsCapacity(t *testing.T) {
	run := AgentRunID("run-origin")
	r := invocationFixture()
	body := strings.Repeat("u", testActiveProjectionDynamicBytes+1)
	call := InvocationToolCall{ID: "call-unresolved", Invocation: "response-unresolved", Name: "process.run", Arguments: []byte(`{}`)}
	result := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolEffectUnknown, Output: body, Source: call.ID, EffectReceipt: "receipt-unresolved", Size: uint64(len(body))}
	r.Content = append(r.Content,
		InvocationContent{ID: call.ID, Kind: "tool_call", Role: "assistant", Call: &call},
		InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result},
	)
	sources := map[string]InvocationProjectionSource{call.ID: {OriginRun: run, Invocation: call.Invocation, Call: call.ID, Receipt: result.EffectReceipt, OutputDigest: sha256.Sum256([]byte(body)), OriginalSize: uint64(len(body)), ExactOpen: true}}
	if _, _, err := projectActiveInvocation(r, run, sources); !errors.Is(err, ErrContextCapacity) {
		t.Fatal("oversized unresolved group did not use the capacity park path", err)
	}
}

func invocationContentHasCall(content []InvocationContent, call string) bool {
	for _, item := range content {
		if item.Call != nil && item.Call.ID == call {
			return true
		}
	}
	return false
}

func countInvocationContentID(content []InvocationContent, id string) int {
	count := 0
	for _, item := range content {
		if item.ID == id {
			count++
		}
	}
	return count
}
