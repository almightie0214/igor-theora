package claude_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestStreamAssistantText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `event: content_block_start
data: {"index":0,"content_block":{"type":"thinking"}}

event: content_block_delta
data: {"index":0,"delta":{"type":"thinking_delta","thinking":"hidden"}}

event: content_block_stop
data: {"index":0}

event: content_block_start
data: {"index":1,"content_block":{"type":"text","text":"one"}}

event: content_block_delta
data: {"index":1,"delta":{"type":"text_delta","text":" two"}}

event: content_block_stop
data: {"index":1}

event: content_block_start
data: {"index":2,"content_block":{"type":"tool_use","id":"c","name":"tool"}}

event: content_block_delta
data: {"index":2,"delta":{"type":"input_json_delta","partial_json":"{}"}}

event: content_block_stop
data: {"index":2}

event: message_delta
data: {"delta":{"stop_reason":"tool_use"}}

event: message_stop
data: {}

`)
	}))
	defer srv.Close()
	auth := &codex.Auth{APIKey: "fixture"}
	opts := claude.Options(auth)
	opts.URL = srv.URL
	client := codex.NewClient(auth, opts, srv.Client())
	var events []codex.StreamEvent
	res, err := client.Complete(t.Context(), codex.Request{Stream: func(e codex.StreamEvent) { events = append(events, e) }})
	if err != nil || res.Status != "completed" || !slices.Equal(events, []codex.StreamEvent{{Text: "one"}, {Text: " two"}}) {
		t.Fatal(res, events, err)
	}
	collected, err := client.Complete(t.Context(), codex.Request{})
	if err != nil || !reflect.DeepEqual(res, collected) || !slices.ContainsFunc(res.Items, func(i codex.Item) bool { return i.Role == "assistant" && i.Text == "one two" }) {
		t.Fatal(collected, err)
	}
}
