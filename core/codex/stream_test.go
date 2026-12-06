package codex_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/cryptotest"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

const responsesSSE = `data: {"type":"response.output_text.delta","delta":"one"}

data: {"type":"response.reasoning_summary_text.delta","delta":"hidden"}

data: {"type":"response.function_call_arguments.delta","delta":"hidden"}

data: {"type":"response.output_text.delta","delta":" two"}

data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"one two"}]}}

data: {"type":"response.completed"}

`

func TestStreamAssistantText(t *testing.T) {
	auth := &codex.Auth{APIKey: "fixture"}
	for _, tc := range []struct {
		name string
		opts codex.Options
		body string
	}{
		{"responses", codex.CodexOptions(auth), responsesSSE},
		{"completions", codex.HiveOptions(), `data: {"choices":[{"delta":{"reasoning_content":"hidden","content":"one"}}]}

data: {"choices":[{"delta":{"content":" two","tool_calls":[{"index":0,"id":"c","function":{"name":"tool","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`},
		{"gemini", codex.VertexOptions(), `data: {"candidates":[{"content":{"parts":[{"text":"hidden","thought":true},{"text":"one"}]}}]}

data: {"candidates":[{"content":{"parts":[{"text":" two"},{"functionCall":{"name":"tool","args":{"key":"hidden"}}}]},"finishReason":"STOP"}]}

`},
		{"anthropic", claude.Options(auth), `event: content_block_start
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

`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			tc.opts.URL = server.URL
			var events []codex.StreamEvent
			client := codex.NewClient(auth, tc.opts, server.Client())
			req := codex.Request{Stream: func(e codex.StreamEvent) { events = append(events, e) }}
			// Gemini assigns a random ID to each tool call. Replay with the same seed.
			cryptotest.SetGlobalRandom(t, 1)
			res, err := client.Complete(t.Context(), req)
			want := []codex.StreamEvent{{Text: "one"}, {Text: " two"}}
			if err != nil || res.Status != "completed" || !slices.Equal(events, want) {
				t.Fatal(res, events, err)
			}
			cryptotest.SetGlobalRandom(t, 1)
			req.Stream = nil
			collected, err := client.Complete(t.Context(), req)
			if err != nil || !reflect.DeepEqual(res, collected) {
				t.Fatalf("streamed %+v, collected %+v: %v", res, collected, err)
			}
			var text strings.Builder
			for _, item := range res.Items {
				if item.Role == "assistant" && item.Kind == "message" {
					text.WriteString(item.Text)
				}
			}
			if text.String() != events[0].Text+events[1].Text {
				t.Fatal(text.String(), events)
			}
		})
	}
}

func TestStreamRestart(t *testing.T) {
	for _, reason := range []string{"idle", "overload"} {
		t.Run(reason, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Retry-After", "0")
				if attempts.Add(1) == 1 {
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"discard\"}\n\n")
					w.(http.Flusher).Flush()
					if reason == "idle" {
						<-r.Context().Done()
					} else {
						fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n")
					}
					return
				}
				io.WriteString(w, responsesSSE)
			}))
			defer server.Close()
			auth := &codex.Auth{APIKey: "fixture"}
			opts := codex.CodexOptions(auth)
			opts.URL = server.URL
			httpClient := codex.NewHTTPClient(250 * time.Millisecond)
			defer httpClient.CloseIdleConnections()
			client := codex.NewClient(auth, opts, httpClient)
			var events []codex.StreamEvent
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			res, err := client.Complete(ctx, codex.Request{Stream: func(e codex.StreamEvent) { events = append(events, e) }})
			want := []codex.StreamEvent{{Text: "discard"}, {Restart: true}, {Text: "one"}, {Text: " two"}}
			if err != nil || attempts.Load() != 2 || !slices.Equal(events, want) || len(res.Items) != 1 || res.Items[0].Text != "one two" {
				t.Fatal(attempts.Load(), res, events, err)
			}
		})
	}
}
