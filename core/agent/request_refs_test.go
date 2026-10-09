package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestAssembleRequestsReadsBothFormats(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	a := codex.Item{Kind: "function_call", CallID: "a", Name: "read_file", Arguments: `{}`}
	b := a
	b.CallID = "b"
	outA := codex.Item{Kind: "function_call_output", CallID: "a", Output: "a output"}
	outB := codex.Item{Kind: "function_call_output", CallID: "b", Output: "b output"}
	thinking := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"plan","signature":"signed"}`)}
	checkpoint := codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint"}
	tools := []codex.ToolSpec{{Name: "read_file", Parameters: json.RawMessage(`{"type":"object"}`)}}
	first := codex.Request{Model: "model", Effort: "high", Instructions: "contract", RunID: "42", CacheKey: "attempt", ServiceTier: "priority", Items: []codex.Item{packet}, Tools: tools}
	second := first
	second.Items = []codex.Item{packet, thinking, a, b, outB, outA}
	third := second
	third.Items = []codex.Item{packet, checkpoint}
	third.Instructions = "changed"
	third.Tools = []codex.ToolSpec{}
	fourth := third
	fourth.Items = []codex.Item{packet, checkpoint, outA}
	want := []codex.Request{first, second, third, fourth}
	shared := []EventRecord{
		requestJSONEvent(t, ModelResponse, codex.Response{Items: []codex.Item{thinking, a, b}}),
		requestJSONEvent(t, ToolResult, outB),
		requestJSONEvent(t, ToolResult, outA),
	}
	old := []EventRecord{requestJSONEvent(t, ModelRequest, first)}
	old = append(old, shared...)
	for _, request := range want[1:] {
		old = append(old, requestJSONEvent(t, ModelRequest, request))
	}
	refs := []EventRecord{{Kind: ModelRequest, Payload: `{"Model":"model","Effort":"high","Instructions":"contract","RunID":"42","CacheKey":"attempt","ServiceTier":"priority","Tools":[{"Name":"read_file","Description":"","Parameters":{"type":"object"}}],"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"packet"}]}}]}`}}
	refs = append(refs, shared...)
	refs = append(refs,
		EventRecord{Kind: ModelRequest, Payload: `{"Model":"model","Effort":"high","RunID":"42","CacheKey":"attempt","ServiceTier":"priority","Keep":1,"Append":[{"response":0,"index":0},{"response":0,"index":1},{"response":0,"index":2},{"tool_result":"b"},{"tool_result":"a"}]}`},
		EventRecord{Kind: ModelRequest, Payload: `{"Model":"model","Effort":"high","RunID":"42","CacheKey":"attempt","ServiceTier":"priority","Instructions":"changed","Tools":[],"Keep":1,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"# Checkpoint"}]}}]}`},
		EventRecord{Kind: ModelRequest, Payload: `{"Model":"model","Effort":"high","RunID":"42","CacheKey":"attempt","ServiceTier":"priority","Keep":2,"Append":[{"tool_result":"a"}]}`},
	)
	for _, events := range [][]EventRecord{old, refs, append(append([]EventRecord(nil), old[:4]...), refs[4:]...)} {
		before := append([]EventRecord(nil), events...)
		got, err := AssembleRequests(events)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("requests=%+v error=%v, want=%+v", got, err, want)
		}
		if !reflect.DeepEqual(events, before) {
			t.Fatal("input events changed")
		}
		got[0].Items[0].Text = "edited"
		again, err := AssembleRequests(events)
		if err != nil || !reflect.DeepEqual(again, want) {
			t.Fatalf("assembly retained state: %+v %v", again, err)
		}
	}
	t.Run("invalid references", testRequestRefErrors)
	t.Run("empty items", func(t *testing.T) {
		for _, shape := range []string{"null", "[]"} {
			old, err := AssembleRequests([]EventRecord{{Kind: ModelRequest, Payload: `{"Items":` + shape + `}`}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := AssembleRequests([]EventRecord{{Kind: ModelRequest, Payload: `{"Keep":0,"Append":` + shape + `}`}})
			if err != nil || !reflect.DeepEqual(got, old) {
				t.Fatalf("empty items %s: requests=%+v, want=%+v, err=%v", shape, got, old, err)
			}
		}
	})
}

func testRequestRefErrors(t *testing.T) {
	prefix := []EventRecord{
		{Kind: ModelRequest, Payload: `{"Instructions":"contract","Items":[]}`},
		{Kind: ModelResponse, Payload: `{"Items":[{"type":"message","content":[]}]}`},
	}
	for _, tc := range []struct{ name, payload, cause string }{
		{"missing response", `{"Keep":0,"Append":[{"response":1,"index":0}]}`, "response 1 not found"},
		{"missing index", `{"Keep":0,"Append":[{"response":0,"index":1}]}`, "index 1 not found"},
		{"missing result", `{"Keep":0,"Append":[{"tool_result":"missing"}]}`, "tool_result"},
		{"keep too long", `{"Keep":1,"Append":[]}`, "Keep 1"},
		{"negative keep", `{"Keep":-1,"Append":[]}`, "Keep -1"},
		{"unknown reference", `{"Keep":0,"Append":[{"other":0}]}`, "unknown request reference"},
		{"ambiguous reference", `{"Keep":0,"Append":[{"response":0,"index":0,"tool_result":"a"}]}`, "unknown request reference"},
		{"no index", `{"Keep":0,"Append":[{"response":0}]}`, "unknown request reference"},
		{"null index", `{"Keep":0,"Append":[{"response":0,"index":null}]}`, "requires integer"},
		{"negative response", `{"Keep":0,"Append":[{"response":-1,"index":0}]}`, "response -1 not found"},
		{"negative index", `{"Keep":0,"Append":[{"response":0,"index":-1}]}`, "index -1 not found"},
		{"invalid JSON", `{`, "unexpected end"},
		{"invalid keep", `{"Keep":"x","Append":[]}`, "cannot unmarshal"},
		{"invalid item", `{"Keep":0,"Append":[{"item":{"content":42}}]}`, "invalid response item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := append(append([]EventRecord(nil), prefix...), EventRecord{Kind: ModelRequest, Payload: tc.payload})
			got, err := AssembleRequests(events)
			if err == nil || got != nil || !strings.Contains(err.Error(), tc.cause) {
				t.Fatalf("requests=%+v error=%v, want %q", got, err, tc.cause)
			}
		})
	}
	// A later event in the same run cannot satisfy an earlier reference.
	_, err := AssembleRequests([]EventRecord{
		{Kind: ModelRequest, Payload: `{"Keep":0,"Append":[{"tool_result":"a"}]}`},
		{Kind: ToolResult, Payload: `{"type":"function_call_output","call_id":"a","output":"later"}`},
	})
	if err == nil {
		t.Fatal("forward reference accepted")
	}
}

func TestAssembleRequestsIgnoresNonModelResults(t *testing.T) {
	t.Parallel()
	requests, err := AssembleRequests([]EventRecord{{Kind: ToolResult, Payload: `{"output":{"gate":"passed"}}`}})
	if err != nil || len(requests) != 0 {
		t.Fatalf("non-model result: requests=%+v err=%v", requests, err)
	}
}

func requestJSONEvent(t *testing.T, kind string, value any) EventRecord {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return EventRecord{Kind: kind, Payload: string(data)}
}
