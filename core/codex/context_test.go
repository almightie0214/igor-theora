package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestStreamContextErrorCode(t *testing.T) {
	raw, err := os.ReadFile("testdata/context_overflow.sse")
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range []string{string(raw), strings.ReplaceAll(string(raw), "event: response.failed\n", "")} {
		resp, err := DecodeStream(strings.NewReader(stream))
		if err != nil || resp.Status != "failed" || resp.ErrorCode != "context_length_exceeded" || !strings.Contains(resp.Error, "Your input exceeds") {
			t.Fatalf("%+v %v", resp, err)
		}
	}
}

func TestClaudeOverflowHTTPClassification(t *testing.T) {
	for _, tc := range []struct {
		provider string
		status   int
		body     string
		overflow bool
	}{
		{"claude", 400, `{"error":{"message":"prompt is too long test-access"}}`, true},
		{"claude", 400, `{"error":{"message":"invalid model"}}`, false},
		{"codex", 400, `{"error":{"message":"prompt is too long"}}`, false},
		{"claude", 403, `{"error":{"message":"prompt is too long"}}`, false},
	} {
		t.Run(tc.provider+"/"+http.StatusText(tc.status)+"/"+tc.body, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			auth := testAuth()
			auth.Provider = tc.provider
			_, err := NewClient(auth, Options{URL: server.URL}).Complete(context.Background(), Request{})
			if errors.Is(err, ErrContextOverflow) != tc.overflow {
				t.Fatalf("overflow %t: %v", tc.overflow, err)
			}
			var rejected *ErrProviderRejected
			if !tc.overflow && !errors.As(err, &rejected) {
				t.Fatalf("expected rejection: %v", err)
			}
			if calls != 1 || err == nil || strings.Contains(err.Error(), "test-access") {
				t.Fatalf("retries or secret leaked: calls %d: %v", calls, err)
			}
		})
	}
}
