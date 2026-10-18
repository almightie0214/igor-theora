package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func messageFrame(name string, value any) string {
	data, _ := json.Marshal(value)
	return "event: " + name + "\ndata: " + string(data) + "\n\n"
}

func publicFrames() []string {
	return []string{
		"event: message_start\ndata: {\"message\":{\"usage\":{\"input_tokens\":1,\"cache_read_input_tokens\":2,\"cache_creation_input_tokens\":3,\"output_tokens\":1}}}\n\n" +
			"event: content_block_start\ndata: {\"index\":2,\"content_block\":{\"type\":\"tool_use\",\"id\":\"call\",\"name\":\"reply\"}}\n\n" +
			"event: content_block_start\ndata: {\"index\":5,\"content_block\":{\"type\":\"text\",\"text\":\"안\"}}\n\n",
		messageFrame("content_block_delta", map[string]any{"index": 2, "delta": map[string]string{"type": "input_json_delta", "partial_json": `{"text":"\uD83D`}}),
		messageFrame("content_block_delta", map[string]any{"index": 5, "delta": map[string]string{"type": "text_delta", "text": "녕 🌍"}}),
		messageFrame("content_block_delta", map[string]any{"index": 2, "delta": map[string]string{"type": "input_json_delta", "partial_json": `\uDE00"}`}}),
	}
}

const publicTerminal = "event: content_block_stop\ndata: {\"index\":2}\n\nevent: content_block_stop\ndata: {\"index\":5}\n\n" +
	"event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"input_tokens\":0,\"output_tokens\":4}}\n\nevent: message_stop\ndata: {}\n\n"

func publicResponse() codex.Response {
	return codex.Response{Status: "completed", Usage: codex.Usage{Input: 5, CachedInput: 2, Output: 4}, Items: []codex.Item{
		{Kind: "function_call", CallID: "call", Name: "reply", Arguments: `{"text":"\uD83D\uDE00"}`},
		{Kind: "message", Role: "assistant", Text: "안녕 🌍"},
	}}
}

func newStreamClient(t *testing.T, handler http.HandlerFunc) *codex.Client {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	auth := &codex.Auth{Provider: "claude", AccountID: "account", AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	opts := Options(auth)
	opts.URL = server.URL
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	return codex.NewClient(auth, opts)
}

func TestClaudeStreamObserver(t *testing.T) {
	observed := make(chan struct{}, 4)
	client := newStreamClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, frame := range publicFrames() {
			fmt.Fprint(w, frame)
			w.(http.Flusher).Flush()
			// No block-stop or terminal is available until each fragment arrives.
			select {
			case <-observed:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, publicTerminal)
	})
	var events []codex.StreamEvent
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	got, err := client.Complete(ctx, codex.Request{Model: "configured-model", Observer: func(event codex.StreamEvent) error {
		events = append(events, event)
		if event.Op == "append" {
			observed <- struct{}{}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	assertMessageResponse(t, got, publicResponse())
	target := codex.TargetAccount{Provider: "claude", Model: "configured-model", Account: "account"}
	want := []codex.StreamEvent{
		{Op: "begin", Target: target},
		{Op: "append", Kind: "text", Item: 5, Text: "안", Target: target},
		{Op: "append", Kind: "arguments", Item: 2, ItemID: "call", CallID: "call", Name: "reply", Text: `{"text":"\uD83D`, Target: target},
		{Op: "append", Kind: "text", Item: 5, Text: "녕 🌍", Target: target},
		{Op: "append", Kind: "arguments", Item: 2, ItemID: "call", CallID: "call", Name: "reply", Text: `\uDE00"}`, Target: target},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events %+v want %+v", events, want)
	}
	t.Run("split_unicode", func(t *testing.T) {
		var fragments []codex.StreamEvent
		input := strings.Join(publicFrames(), "") + publicTerminal
		got, err := decodeProgress(iotest.OneByteReader(strings.NewReader(input)), func(event codex.StreamEvent) error {
			fragments = append(fragments, event)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		assertMessageResponse(t, got, publicResponse())
		for i := range fragments {
			fragments[i].Target = target
		}
		if !reflect.DeepEqual(fragments, want[1:]) {
			t.Fatalf("split fragments %+v", fragments)
		}
		plain, err := decodeStream(strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		assertMessageResponse(t, plain, publicResponse())
	})
}

func TestClaudeStreamPrivateBlocks(t *testing.T) {
	fixture, err := os.ReadFile("testdata/thinking.sse")
	if err != nil {
		t.Fatal(err)
	}
	var events []codex.StreamEvent
	got, err := decodeProgress(strings.NewReader(string(fixture)), func(event codex.StreamEvent) error {
		events = append(events, event)
		return nil
	})
	if err != nil || len(events) != 0 {
		t.Fatalf("private events %+v error %v", events, err)
	}
	plain, err := decodeStream(strings.NewReader(string(fixture)))
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("private response %+v error %v", got, err)
	}
	assertMessageResponse(t, got, plain)
	// Even public-looking deltas on private or missing blocks must not escape.
	for _, block := range []string{"thinking", "redacted_thinking", "unknown"} {
		input := messageFrame("content_block_start", map[string]any{"index": 0, "content_block": map[string]string{"type": block, "text": "private"}}) +
			"event: content_block_delta\ndata: {\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"private\"}}\n\n" +
			"event: content_block_delta\ndata: {\"index\":9,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"private\"}}\n\nevent: message_stop\ndata: {}\n\n"
		_, err := decodeProgress(strings.NewReader(input), func(event codex.StreamEvent) error {
			t.Errorf("private block %s: %+v", block, event)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Run("retry", checkClaudeStreamRetry)
}

func TestClaudeStreamObserverFailure(t *testing.T) {
	calls := 0
	client := newStreamClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		// A completed tool already exists before the later sink failure.
		fmt.Fprint(w, "event: content_block_start\ndata: {\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"discard\",\"name\":\"run\"}}\n\nevent: content_block_stop\ndata: {\"index\":0}\n\n"+strings.Join(publicFrames(), "")+publicTerminal)
	})
	// Use a provider sentinel as the sink cause to detect incorrect retry.
	got, err := client.Complete(context.Background(), codex.Request{Observer: func(event codex.StreamEvent) error {
		if event.Op == "append" {
			return codex.ErrStreamBroken
		}
		return nil
	}})
	var delivery *codex.ErrStreamObserver
	if !errors.As(err, &delivery) || delivery.Cause != codex.ErrStreamBroken || errors.Is(err, codex.ErrProviderUnavailable) || calls != 1 || !reflect.DeepEqual(got, codex.Response{}) {
		t.Fatalf("response %+v error %v calls %d", got, err, calls)
	}
}

func TestClaudeStreamObserverStopsRead(t *testing.T) {
	cause := errors.New("sink write failed")
	calls := 0
	input := strings.NewReader(strings.Join(publicFrames(), "") + publicTerminal)
	_, err := decodeProgress(input, func(codex.StreamEvent) error {
		calls++
		return cause
	})
	var delivery *codex.ErrStreamObserver
	if !errors.As(err, &delivery) || delivery.Cause != cause || calls != 1 {
		t.Fatalf("error %v calls %d", err, calls)
	}
}
