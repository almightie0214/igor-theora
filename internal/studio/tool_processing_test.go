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

func TestClassifyToolErrorDistinguishesDenyAndCapability(t *testing.T) {
	denied := classifyToolError(errors.New("Tool denied"))
	if denied.Code != ToolCodePermissionDenied || denied.Error() != "Tool denied" {
		t.Fatal(denied)
	}
	unavailable := classifyToolError(ErrProcessAuthority)
	if unavailable.Code != ToolCodeCapabilityUnavailable || unavailable.Code.Correctable() {
		t.Fatal(unavailable)
	}
	wait := &toolWaitError{Reasons: []string{string(ToolCodeDefinitionConflict)}, cause: ErrConflict}
	if got := toolWaitReasons(wait); !slices.Equal(got, []string{string(ToolCodeDefinitionConflict)}) {
		t.Fatal(got)
	}
	if toolWaitReasons(ErrConflict) != nil {
		t.Fatal("generic conflict became a Tool wait")
	}
}
