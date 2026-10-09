package claude

import (
	"bytes"
	"context"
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
