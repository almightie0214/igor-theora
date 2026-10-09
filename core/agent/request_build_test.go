package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestBuildRequestRefsIsPure(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	out := codex.Item{Kind: "function_call_output", CallID: "a", Name: "read_file", Output: "output"}
	responseItem := codex.Item{Kind: "message", Role: "assistant", Text: "answer"}
	prev := codex.Request{Instructions: "before", Items: []codex.Item{packet, out}, Tools: []codex.ToolSpec{{Name: "read_file"}}}
	req := prev
	req.Items = []codex.Item{packet, responseItem, out}
	req.Instructions, req.Tools = "", nil
	responses := [][]codex.Item{{responseItem}}
	outputs := map[string]codex.Item{"a": out}
	before, _ := json.Marshal([]any{prev, responses, outputs, req})
	data, err := BuildRequestRefs(&prev, responses, outputs, req)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["Keep"]) != "1" || string(fields["Instructions"]) != `""` || string(fields["Tools"]) != "null" {
		t.Fatalf("shrink/header reset payload=%s", data)
	}
	added := requestAppend(t, fields)
	if len(added) != 2 || string(added[0]["response"]) != "0" || string(added[0]["index"]) != "0" || string(added[1]["tool_result"]) != `"a"` {
		t.Fatalf("matching response/result not referenced: %s", data)
	}
	after, _ := json.Marshal([]any{prev, responses, outputs, req})
	if string(before) != string(after) {
		t.Fatal("builder mutated input")
	}
	again, err := BuildRequestRefs(&prev, responses, outputs, req)
	if err != nil || string(again) != string(data) {
		t.Fatalf("non-deterministic builder: %s %v", again, err)
	}
}

func TestBuildRequestRefsEmptyItems(t *testing.T) {
	t.Parallel()
	for _, items := range [][]codex.Item{nil, {}} {
		req := codex.Request{Items: items}
		data, err := BuildRequestRefs(nil, nil, nil, req)
		if err != nil {
			t.Fatal(err)
		}
		got, err := AssembleRequests([]EventRecord{{Kind: ModelRequest, Payload: string(data)}})
		if err != nil || !reflect.DeepEqual(got[0], req) {
			t.Fatalf("empty items shape changed: %v %v", got, err)
		}
	}
}

func TestRequestRefsStopsOnUnrepresentableInline(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	// Syntactically valid Raw with no type cannot round trip through the item
	// decoder. Even the all-inline fallback must be checked, not written blindly.
	s.Prior = &Conversation{Items: []codex.Item{{Kind: "reasoning", Raw: json.RawMessage(`{}`)}}}
	events := captureRequestEvents(&s)
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if len(p.requests) != 0 || len(*events) != 0 {
		t.Fatal("unrepresentable request sent or recorded")
	}
}
