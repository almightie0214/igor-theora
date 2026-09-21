package studio

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestInspectNativeTurnClassifiesCorrectableCalls(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.Tools = nativeToolDefinitions([]string{"workspace.read"})
	events[1].Content.Call.Arguments = json.RawMessage(`{"path":"x","content":"hidden"}`)
	inspection, err := inspectNativeTurn(r, events)
	if err != nil || inspection.Output != nil || inspection.Binding != nil || len(inspection.Calls) != 1 {
		t.Fatalf("%+v %v", inspection, err)
	}
	got := inspection.Calls[0].Err
	if got == nil || got.Code != ToolCodeInvalidArgument || !got.Code.Correctable() || len(got.Fields) == 0 {
		t.Fatalf("%+v", got)
	}
}

func TestInspectNativeTurnPartialJSONIsInvalidArgument(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.Tools = nativeToolDefinitions([]string{"workspace.read"})
	events[1].Content.Call.Arguments = json.RawMessage(`{"path":`)
	inspection, err := inspectNativeTurn(r, events)
	if err != nil || len(inspection.Calls) != 1 || inspection.Calls[0].Err == nil || inspection.Calls[0].Err.Code != ToolCodeInvalidArgument {
		t.Fatalf("%+v %v", inspection, err)
	}
}

func TestInspectNativeTurnUnknownToolAndMalformedBinding(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.Tools = nativeToolDefinitions([]string{"workspace.read"})
	events[1].Content.Call.Name = "workspace.delete"
	inspection, err := inspectNativeTurn(r, events)
	if err != nil || len(inspection.Calls) != 1 || inspection.Calls[0].Err == nil || inspection.Calls[0].Err.Code != ToolCodeUnknownTool {
		t.Fatalf("%+v %v", inspection, err)
	}
	events = invocationEvents()
	events[1].Content.Call.ID = ""
	inspection, err = inspectNativeTurn(r, events)
	if err != nil || inspection.Binding == nil || inspection.Binding.Code != ToolCodeMalformedBinding {
		t.Fatalf("%+v %v", inspection, err)
	}
}

func TestInspectNativeTurnKeepsUnknownEffectAndPlansSiblings(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.Tools = nativeToolDefinitions([]string{"workspace.read"})
	events[2].Terminal.Effect = "unknown"
	if _, err := inspectNativeTurn(r, events); err == nil {
		t.Fatal("unknown effect treated as processing")
	}
	events = invocationEvents()
	second := *events[1].Content
	second.ID = "item-2"
	second.Call = &InvocationToolCall{ID: "call-2", Invocation: "inv-1", Name: "workspace.read", Arguments: json.RawMessage(`{"path":"y","extra":true}`)}
	events = []InvocationEvent{events[0], events[1], {Invocation: "inv-1", ID: "e2b", Sequence: 2, Kind: "content", Content: &second}, events[2]}
	events[3].Sequence = 3
	inspection, err := inspectNativeTurn(r, events)
	if err != nil || len(inspection.Calls) != 2 || inspection.Calls[0].Err != nil || inspection.Calls[1].Err == nil {
		t.Fatalf("%+v %v", inspection, err)
	}
}

func TestUniqueToolNamesAndProcessingCodes(t *testing.T) {
	if got := uniqueToolNames([]string{"workspace.read", "tool.request", "workspace.read", "tool.request"}); !slices.Equal(got, []string{"workspace.read", "tool.request"}) {
		t.Fatal(got)
	}
	if !ToolCodeInvalidArgument.Correctable() || ToolCodeCapabilityUnavailable.Correctable() || ToolCodeDefinitionConflict.Correctable() {
		t.Fatal("correctable split")
	}
	if ToolCodeInvalidArgument.NextAction() != "correct_arguments" || ToolCodeCapabilityUnavailable.NextAction() != "repair_configuration" {
		t.Fatal("next action")
	}
}

func TestTemporaryBrokerMissingIsCapabilityNotCrewDeny(t *testing.T) {
	s, _, call := temporaryStudioFixture(t)
	_, err := s.DispatchTool(context.Background(), call)
	if classifyToolError(err).Code != ToolCodeCapabilityUnavailable {
		t.Fatal(err)
	}
	call.ID = "patch"
	call.Tool = "workspace.patch"
	call.Files = []PatchFile{{Path: "new.txt", Operation: "create", Content: "one"}}
	_, err = s.DispatchTool(context.Background(), call)
	if classifyToolError(err).Code != ToolCodePermissionDenied {
		t.Fatal(err)
	}
}

func TestEmptyCeilingIsCrewDenialNotCapability(t *testing.T) {
	s, _, call := temporaryStudioFixture(t)
	if _, err := s.DispatchTool(context.Background(), call); classifyToolError(err).Code != ToolCodeCapabilityUnavailable {
		t.Fatal("unbound broker", err)
	}
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(_ context.Context, _ RunManifest, _, tool, _, _ string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Tool: tool, Status: "denied", Reason: "empty ceiling"}, nil
		},
		Use: func(context.Context, RunManifest, string, func() error) error { return errors.New("Tool denied") },
	})
	r, err := s.DispatchTool(context.Background(), call)
	if err != nil || r.Status != ToolSucceeded {
		t.Fatal(r, err)
	}
	var recorded struct {
		Decision TemporaryToolDecision
		Applied  bool
	}
	if json.Unmarshal(r.Output, &recorded) != nil || recorded.Decision.Status != "denied" || recorded.Applied {
		t.Fatal(string(r.Output))
	}
}

func TestClassifyToolErrorDistinguishesDenyAndCapability(t *testing.T) {
	denied := classifyToolError(errors.New("Tool denied"))
	if denied.Code != ToolCodePermissionDenied || denied.Error() != "Tool denied" {
		t.Fatal(denied)
	}
	unavailable := classifyToolError(ErrProcessAuthority)
	if unavailable.Code != ToolCodeCapabilityUnavailable || unavailable.Code.Correctable() {
		t.Fatal(unavailable)
	}
	staleProfile := classifyToolError(ErrProcessProfileStale)
	if staleProfile.Code != ToolCodeCapabilityUnavailable || staleProfile.Code.Correctable() {
		t.Fatal(staleProfile)
	}
	wait := &toolWaitError{Reasons: []string{string(ToolCodeDefinitionConflict)}, cause: ErrConflict}
	if got := toolWaitReasons(wait); !slices.Equal(got, []string{string(ToolCodeDefinitionConflict)}) {
		t.Fatal(got)
	}
	if got := classifyToolError(wait); got.Code != ToolCodeDefinitionConflict {
		t.Fatal("definition conflict became a persistence failure", got)
	}
	if toolWaitReasons(ErrConflict) != nil {
		t.Fatal("generic conflict became a Tool wait")
	}
	query := classifyToolError(errors.New("temporary states query failed"))
	if query.Code != ToolCodeInvestigationRequired || query.Code.Correctable() || query.Code.NextAction() != "inspect_owner_evidence" {
		t.Fatal(query)
	}
	if got := toolWaitReasons(query); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestTransactionBoundaryPreservesPersistenceCause(t *testing.T) {
	boundary := errors.Join(ErrConflict, &transactionBoundaryError{cause: errors.New("rollback failed")})
	if got := classifyToolError(toolTransactionPersistenceError(boundary)); got.Code != ToolCodeProcessingUncommitted || !errors.Is(got, ErrConflict) {
		t.Fatal("Tool transaction boundary lost persistence or conflict evidence", got)
	}
	if got := toolWaitReasons(submissionTransactionPersistenceError(boundary)); len(got) != 1 || got[0] != SubmissionCodeProcessingUncommitted {
		t.Fatal("submission transaction boundary lost persistence evidence", got)
	}
}

func TestTemporaryBrokerLossAfterReopenIsCapabilityUnavailable(t *testing.T) {
	s, _, request := temporaryStudioFixture(t)
	port := TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error { return apply() },
	}
	s.BindTemporaryTools(port)
	if _, err := s.DispatchTool(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	patch := ToolCall{Lane: request.Lane, Run: request.Run, Invocation: "after-reopen", ID: "patch", Tool: "workspace.patch", Files: []PatchFile{{Path: "new.txt", Operation: "create", Content: "one"}}}
	_, err = reopened.DispatchTool(t.Context(), patch)
	if got := classifyToolError(err); got == nil || got.Code != ToolCodeCapabilityUnavailable || got.Code.Correctable() {
		t.Fatal("missing temporary Tool broker became Crew denial", got)
	}
}
