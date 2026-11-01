package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestClaudeStream(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ClaudeBrokenStreamRetries", checkClaudeBrokenStreamRetries},
		{"ClaudeStreamModels", checkClaudeStreamModels},
		{"ClaudeStreamObserver", checkClaudeStreamObserver},
		{"ClaudeStreamPrivateBlocks", checkClaudeStreamPrivateBlocks},
		{"ClaudeStreamObserverFailure", checkClaudeStreamObserverFailure},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkClaudeBrokenStreamRetries(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	partial, _, found := strings.Cut(string(fixture), "event: message_stop")
	if !found {
		t.Fatal("fixture has no terminal event")
	}
	partial = strings.ReplaceAll(partial, "Hello", "discarded")
	partial = strings.Replace(partial, `"message":{"usage":`, `"message":{"model":"discarded-model","usage":`, 1)
	complete := strings.Replace(string(fixture), `"message":{"usage":`, `"message":{"model":"served-model","usage":`, 1)
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(bodies) == 1 {
			io.WriteString(w, partial)
			return
		}
		io.WriteString(w, complete)
	}))
	defer server.Close()
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	opts := Options(auth)
	opts.URL = server.URL
	var waits []time.Duration
	opts.Wait = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
	got, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Provider: "claude", Model: "configured-model", Items: []codex.Item{{Kind: "message", Role: "user", Text: "Hello"}}})
	thirty := 30
	wantUsage := codex.Usage{Input: 60, Output: 7, CachedInput: 20, Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true}, CacheWriteTotal: &thirty}
	if err != nil || got.Status != "completed" || len(got.Items) != 1 || got.Items[0].Text != "Hello world" || !reflect.DeepEqual(got.Usage, wantUsage) || !reflect.DeepEqual(got.Served, []string{"served-model"}) {
		t.Fatalf("response %+v error %v", got, err)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, waits)
	}
}

func checkClaudeStreamModels(t *testing.T) {
	start := func(model any) string {
		return messageFrame("message_start", map[string]any{"message": map[string]any{"model": model, "usage": map[string]int{"input_tokens": 9}}})
	}
	for _, tc := range []struct {
		name  string
		start string
		want  []string
	}{
		{"missing and empty", messageFrame("message_start", map[string]any{"message": map[string]any{"usage": map[string]int{"input_tokens": 9}}}) + start("") + start(nil), nil},
		{"invalid type", start(17) + start(map[string]string{"id": "not-a-name"}), nil},
		{"distinct in order", start("claude-b ") + start("claude-a") + start("claude-b ") + start(""), []string{"claude-b ", "claude-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := tc.start + messageFrame("message_delta", map[string]any{
				"message": map[string]string{"model": "not-a-start"},
				"delta":   map[string]string{"stop_reason": "end_turn"},
				"usage":   map[string]int{"output_tokens": 4},
			}) + messageFrame("message_stop", map[string]any{})
			got, err := Options(nil).Decode(strings.NewReader(stream), nil)
			wantUsage := codex.Usage{Input: 9, Output: 4, Known: &codex.UsageKnown{Output: true}}
			if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Usage, wantUsage) || !reflect.DeepEqual(got.Served, tc.want) {
				t.Fatalf("response %+v error %v, want models %v", got, err, tc.want)
			}
		})
	}
}

func checkClaudeStreamObserver(t *testing.T) {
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
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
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
		plain, err := decodeProgress(strings.NewReader(input), nil)
		if err != nil {
			t.Fatal(err)
		}
		assertMessageResponse(t, plain, publicResponse())
	})
}

func checkClaudeStreamPrivateBlocks(t *testing.T) {
	fixture, err := os.ReadFile("testdata/thinking.sse")
	if err != nil {
		t.Fatal(err)
	}
	var events []codex.StreamEvent
	got, err := decodeProgress(strings.NewReader(string(fixture)), func(event codex.StreamEvent) error {
		events = append(events, event)
		return nil
	})
	want := []codex.StreamEvent{{Op: "append", Kind: "summary", Item: 0, Text: "First "}, {Op: "append", Kind: "summary", Item: 0, Text: "think."}}
	if err != nil || !reflect.DeepEqual(events, want) {
		t.Fatalf("private events %+v error %v", events, err)
	}
	plain, err := decodeProgress(strings.NewReader(string(fixture)), nil)
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("private response %+v error %v", got, err)
	}
	assertMessageResponse(t, got, plain)
	// Public-looking deltas on private or missing blocks must not escape.
	for _, block := range []string{"thinking", "redacted_thinking", "unknown"} {
		input := messageFrame("content_block_start", map[string]any{"index": 0, "content_block": map[string]string{"type": block, "text": "private", "thinking": "initial"}}) +
			"event: content_block_delta\ndata: {\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"private\"}}\n\n" +
			"event: content_block_delta\ndata: {\"index\":9,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"private\"}}\n\nevent: message_stop\ndata: {}\n\n"
		input = strings.Replace(input, "event: message_stop", messageFrame("content_block_delta", map[string]any{"index": 0, "delta": map[string]string{"type": "thinking_delta", "thinking": "delta"}})+"event: message_stop", 1)
		var fragments []codex.StreamEvent
		_, err := decodeProgress(strings.NewReader(input), func(event codex.StreamEvent) error {
			fragments = append(fragments, event)
			return nil
		})
		var expected []codex.StreamEvent
		if block == "thinking" {
			expected = []codex.StreamEvent{{Op: "append", Kind: "summary", Text: "initial"}, {Op: "append", Kind: "summary", Text: "delta"}}
		}
		if !reflect.DeepEqual(fragments, expected) {
			t.Fatalf("block %s: %+v", block, fragments)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Run("retry", checkClaudeStreamRetry)
}

func checkClaudeStreamObserverFailure(t *testing.T) {
	calls := 0
	client := newStreamClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		// A completed tool already exists before the later sink failure.
		fmt.Fprint(w, "event: content_block_start\ndata: {\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"discard\",\"name\":\"run\"}}\n\nevent: content_block_stop\ndata: {\"index\":0}\n\n"+strings.Join(publicFrames(), "")+publicTerminal)
	})
	// A provider sentinel as the sink cause detects incorrect retry.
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

const publicTerminal = "event: content_block_stop\ndata: {\"index\":2}\n\nevent: content_block_stop\ndata: {\"index\":5}\n\n" +
	"event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"input_tokens\":0,\"output_tokens\":4}}\n\nevent: message_stop\ndata: {}\n\n"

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

func messageFrame(name string, value any) string {
	data, _ := json.Marshal(value)
	return "event: " + name + "\ndata: " + string(data) + "\n\n"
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

func publicResponse() codex.Response {
	three := 3
	return codex.Response{Status: "completed", Usage: codex.Usage{Input: 5, CachedInput: 2, Output: 4, Known: &codex.UsageKnown{Input: true, CachedInput: true, Output: true}, CacheWriteTotal: &three}, Items: []codex.Item{
		{Kind: "function_call", CallID: "call", Name: "reply", Arguments: `{"text":"\uD83D\uDE00"}`},
		{Kind: "message", Role: "assistant", Text: "안녕 🌍"},
	}}
}

func checkClaudeStreamRetry(t *testing.T) {
	for _, ending := range []string{"broken", "overloaded"} {
		t.Run(ending, func(t *testing.T) { checkClaudeRetryEnding(t, ending) })
	}
}

func checkClaudeRetryEnding(t *testing.T, ending string) {
	private, err := os.ReadFile("testdata/thinking.sse")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	prefix, _, _ := strings.Cut(string(private), "event: message_delta")
	prefix += "event: content_block_start\ndata: {\"index\":5,\"content_block\":{\"type\":\"text\",\"text\":\"discarded\"}}\n\nevent: content_block_stop\ndata: {\"index\":5}\n\n"
	if ending == "overloaded" {
		prefix += "event: error\ndata: {\"error\":{\"type\":\"overloaded_error\",\"message\":\"private-error\"}}\n\n"
	}
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			io.WriteString(w, prefix)
			return
		}
		w.Write(text)
	}))
	defer server.Close()
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	opts := Options(auth)
	opts.URL = server.URL
	var ops []string
	var waits []time.Duration
	opts.Wait = func(_ context.Context, delay time.Duration) error {
		if len(ops) == 0 || ops[len(ops)-1] != "invalidate" {
			t.Errorf("preview not invalidated before wait: %v", ops)
		}
		waits = append(waits, delay)
		return nil
	}
	got, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Model: "configured-model", Observer: func(event codex.StreamEvent) error {
		ops = append(ops, event.Op+event.Text)
		return nil
	}})
	if ending == "overloaded" {
		// A provider error is returned, not retried, but its preview is still invalidated.
		if !errors.Is(err, codex.ErrProviderUnavailable) || len(bodies) != 1 || len(waits) != 0 || !reflect.DeepEqual(ops, []string{"begin", "appendFirst ", "appendthink.", "appenddiscarded", "invalidate"}) {
			t.Fatalf("error %v bodies %d waits %v ops %v", err, len(bodies), waits, ops)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodeProgress(strings.NewReader(string(text)), nil)
	if err != nil {
		t.Fatal(err)
	}
	assertMessageResponse(t, got, want)
	if !reflect.DeepEqual(ops, []string{"begin", "appendFirst ", "appendthink.", "appenddiscarded", "invalidate", "begin", "appendHello", "append world"}) {
		t.Fatalf("ops %v", ops)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, waits)
	}
}
