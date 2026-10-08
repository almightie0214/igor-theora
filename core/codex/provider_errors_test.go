package codex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func failedEvent(code, message string) string {
	return fmt.Sprintf("event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"partial\"}]}}\n\nevent: response.failed\ndata: {\"response\":{\"error\":{\"code\":%q,\"message\":%q},\"usage\":{\"input_tokens\":9,\"output_tokens\":4,\"input_tokens_details\":{\"cached_tokens\":2}}}}\n\n", code, message)
}

func scriptedClient(t *testing.T, handler http.HandlerFunc) (*Client, *[]time.Duration) {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	var waits []time.Duration
	client := NewClient(testAuth(), Options{URL: server.URL, Wait: func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	}})
	return client, &waits
}

func TestOverloadedFailedStreamRetries(t *testing.T) {
	t.Run("completed", func(t *testing.T) { checkOverloadedThenCompleted(t) })
	for _, code := range []string{"server_is_overloaded", "server_error"} {
		t.Run(code, func(t *testing.T) { checkOverloadedLimit(t, code) })
	}
	t.Run("other", func(t *testing.T) { checkOtherFailedNoRetry(t) })
}

func checkOverloadedThenCompleted(t *testing.T) {
	var bodies [][]byte
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		calls++
		if calls == 1 {
			fmt.Fprint(w, failedEvent("server_is_overloaded", "Our servers are currently overloaded. Please try again later."))
			return
		}
		respondText(t, w)
	})
	got, err := client.Complete(context.Background(), Request{Model: "m", Items: []Item{{Kind: "message", Role: "user", Text: "same"}}})
	if err != nil || got.Status != "completed" || len(got.Items) != 1 || got.Items[0].Text != "pong" {
		t.Fatalf("second completed missing: %+v %v", got, err)
	}
	if calls != 2 || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second}) || !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatalf("calls %d delays %v same body %v", calls, *waits, bytes.Equal(bodies[0], bodies[1]))
	}
}

func checkOverloadedLimit(t *testing.T, code string) {
	calls := 0
	message := "busy test-access"
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, failedEvent(code, message))
	})
	got, err := client.Complete(context.Background(), Request{Model: "m"})
	var rejected *ErrProviderRejected
	if calls != 6 || got.Status != "" || len(got.Items) != 0 || got.Usage != (Usage{}) || got.Error != "" || got.ErrorCode != "" || !errors.Is(err, ErrProviderUnavailable) || errors.As(err, &rejected) {
		t.Fatalf("calls %d response %+v err %v", calls, got, err)
	}
	if !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}) {
		t.Fatal(*waits)
	}
	if !strings.Contains(err.Error(), code) || !strings.Contains(err.Error(), "busy") || strings.Contains(err.Error(), "test-access") {
		t.Fatal(err)
	}
}

func checkOtherFailedNoRetry(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, failedEvent("invalid_model", "bad model"))
	})
	got, err := client.Complete(context.Background(), Request{Model: "m"})
	if err != nil || calls != 1 || len(*waits) != 0 || got.Status != "failed" || got.ErrorCode != "invalid_model" || got.Error != "bad model" || got.Usage != (Usage{9, 4, 2}) || len(got.Items) != 1 {
		t.Fatalf("calls %d waits %v response %+v err %v", calls, *waits, got, err)
	}
}

func TestModelUnsupportedIsNotRejected(t *testing.T) {
	t.Run("unsupported", func(t *testing.T) { checkModelUnsupported(t) })
	t.Run("other 400", func(t *testing.T) { checkOtherBadRequest(t) })
}

func checkModelUnsupported(t *testing.T) {
	calls := 0
	body := `{"detail":"The 'm' model is not supported when using Codex with a ChatGPT account."}`
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, body)
	})
	_, err := client.Complete(context.Background(), Request{Model: "m"})
	var unsupported *ErrModelUnsupported
	var rejected *ErrProviderRejected
	if calls != 1 || len(*waits) != 0 || !errors.As(err, &unsupported) || !errors.Is(err, ErrProviderUnavailable) || errors.As(err, &rejected) {
		t.Fatalf("calls %d waits %v err %v", calls, *waits, err)
	}
	if unsupported.Status != 400 || !strings.Contains(unsupported.Body, "model is not supported") {
		t.Fatal(unsupported)
	}
}

func checkOtherBadRequest(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"detail":"Unsupported service_tier: fast"}`)
	})
	_, err := client.Complete(context.Background(), Request{Model: "m"})
	var unsupported *ErrModelUnsupported
	var rejected *ErrProviderRejected
	if calls != 1 || len(*waits) != 0 || errors.As(err, &unsupported) || !errors.As(err, &rejected) || rejected.Status != 400 {
		t.Fatalf("calls %d waits %v err %v", calls, *waits, err)
	}
}
