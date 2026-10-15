package claude

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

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
		// Keep the existing Claude provider-error return policy, but invalidate
		// its preview just like every other unsuccessful shared Client attempt.
		if !errors.Is(err, codex.ErrProviderUnavailable) || len(bodies) != 1 || len(waits) != 0 || !reflect.DeepEqual(ops, []string{"begin", "appenddiscarded", "invalidate"}) {
			t.Fatalf("error %v bodies %d waits %v ops %v", err, len(bodies), waits, ops)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodeStream(strings.NewReader(string(text)))
	if err != nil {
		t.Fatal(err)
	}
	assertMessageResponse(t, got, want)
	if !reflect.DeepEqual(ops, []string{"begin", "appenddiscarded", "invalidate", "begin", "appendHello", "append world"}) {
		t.Fatalf("ops %v", ops)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, waits)
	}
}

func TestClaudeBrokenStreamRetries(t *testing.T) {
	fixture, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Fatal(err)
	}
	partial, _, found := strings.Cut(string(fixture), "event: message_stop")
	if !found {
		t.Fatal("fixture has no terminal event")
	}
	partial = strings.ReplaceAll(partial, "Hello", "discarded")
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(bodies) == 1 {
			io.WriteString(w, partial)
			return
		}
		w.Write(fixture)
	}))
	defer server.Close()
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	opts := Options(auth)
	opts.URL = server.URL
	var waits []time.Duration
	opts.Wait = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
	got, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{Provider: "claude", Model: "configured-model", Items: []codex.Item{{Kind: "message", Role: "user", Text: "Hello"}}})
	if err != nil || got.Status != "completed" || len(got.Items) != 1 || got.Items[0].Text != "Hello world" || got.Usage != (codex.Usage{Input: 60, Output: 7, CachedInput: 20}) {
		t.Fatalf("response %+v error %v", got, err)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, waits)
	}
}
