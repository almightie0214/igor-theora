package studio

import (
	"encoding/json"
	"os"
	"testing"
)

func TestNativeTurnProtocolRejectsTextToolAndUnsafeEvidence(t *testing.T) {
	for _, name := range []string{"text tool", "partial", "unknown", "schema", "unknown name", "wrong terminal"} {
		t.Run(name, func(t *testing.T) {
			r, events := invocationFixture(), invocationEvents()
			r.Tools = nativeToolDefinitions([]string{"workspace.read"})
			switch name {
			case "text tool":
				events[1].Content = &InvocationContent{ID: "text", Kind: "text", Role: "assistant", Text: `{"kind":"tool","tool":{"name":"workspace_read","path":"x"}}`}
				events[2].Terminal.Reason = "completed"
			case "partial":
				events[1].Content.Call.Arguments = json.RawMessage(`{"path":`)
			case "unknown":
				events[2].Terminal.Effect = "unknown"
			case "schema":
				events[1].Content.Call.Arguments = json.RawMessage(`{"path":"x","content":"hidden"}`)
			case "unknown name":
				events[1].Content.Call.Name = "workspace.delete"
			case "wrong terminal":
				events[2].Terminal.Reason = "completed"
			}
			if _, _, err := planNativeTurn(r, events); err == nil {
				t.Fatal("unsafe turn accepted")
			}
		})
	}
}

// The pinned tool_use/input_json_delta fixture is mapped by a test-only adapter.
func TestNativeOtherProviderConformance(t *testing.T) {
	raw, err := os.ReadFile("testdata/invocation-anthropic.json")
	if err != nil {
		t.Fatal(err)
	}
	var wire []map[string]json.RawMessage
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var meaning fixtureMeaning
	for _, event := range wire {
		var kind string
		_ = json.Unmarshal(event["type"], &kind)
		meaning.anthropic(kind, event)
	}
	request, events := invocationFixture(), invocationEvents()
	request.Scope.Provider = "anthropic"
	request.Tools = nativeToolDefinitions([]string{"workspace.read"})
	events[1].Content.Call.Arguments = json.RawMessage(meaning.args)
	calls, output, err := planNativeTurn(request, events)
	if err != nil || output != nil || len(calls) != 1 || calls[0].Path != "x" {
		t.Fatalf("%+v %v", calls, err)
	}
}

func TestNativeTurnProtocolPlansCallsAndRoleSubmission(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.Tools = nativeToolDefinitions([]string{"workspace.read"})
	calls, output, err := planNativeTurn(r, events)
	if err != nil || len(calls) != 1 || output != nil || calls[0].Path != "x" {
		t.Fatalf("%+v %v", calls, err)
	}
	events[1].Content = &InvocationContent{ID: "final", Kind: "text", Role: "assistant", Text: `{"contract":"implementation_result","summary":"done","reference":"artifact"}`}
	events[2].Terminal.Reason = "completed"
	calls, output, err = planNativeTurn(r, events)
	if err != nil || len(calls) != 0 || output == nil {
		t.Fatalf("%+v %v", output, err)
	}
}
