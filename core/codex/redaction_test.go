package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInFlightCredentialsAreRedactedAfterConcurrentRefresh(t *testing.T) {
	for _, mode := range []string{"rejection", "failed-stream", "rate-limit"} {
		t.Run(mode, func(t *testing.T) {
			auth := testAuth()
			auth.path = filepath.Join(t.TempDir(), "auth.json")
			if err := saveAuth(auth); err != nil {
				t.Fatal(err)
			}
			started, release := make(chan struct{}), make(chan struct{})
			var logs bytes.Buffer
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","id_token":"new-id","expires_in":3600}`))
					return
				}
				close(started)
				<-release
				emitTokenError(w, mode, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client := NewClient(auth, Options{URL: server.URL, TokenURL: server.URL + "/token", Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Wait: func(context.Context, time.Duration) error { return context.Canceled }})
			outcome := make(chan string, 1)
			go func() {
				response, err := client.Complete(ctx, Request{})
				if err != nil {
					outcome <- err.Error()
					return
				}
				outcome <- response.Error
			}()
			<-started
			err := auth.Refresh(ctx, client)
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			message := <-outcome
			if strings.Contains(message+logs.String(), "test-access") {
				t.Fatal("request credential leaked after concurrent refresh")
			}
			if !strings.Contains(message+logs.String(), "[redacted]") {
				t.Fatal("redaction path not exercised")
			}
		})
	}
}

func emitTokenError(w http.ResponseWriter, mode, token string) {
	switch mode {
	case "rejection":
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]string{"message": "request denied for " + token})
	case "failed-stream":
		w.Write([]byte("event: response.failed\ndata: {\"response\":{\"error\":{\"message\":\"" + token + "\"}}}\n\n"))
	case "rate-limit":
		w.Header().Set("X-Codex-Reason", token)
		w.WriteHeader(429)
	}
}
