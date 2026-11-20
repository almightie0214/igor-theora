package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSecretRedaction(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"NoTokenInErrors", checkNoTokenInErrors},
		{"PrivateKey", checkPrivateKeyRedaction},
		{"CoralKeyRedaction", checkCoralKeyRedaction},
		{"PortalSessionKey", checkPortalSessionKeyRedaction},
		{"InFlightCredentialsAreRedactedAfterConcurrentRefresh", checkInFlightCredentialsAreRedactedAfterConcurrentRefresh},
		{"StreamErrorIsScrubbed", checkStreamErrorIsScrubbed},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkPrivateKeyRedaction(t *testing.T) {
	raw, _ := serviceFixture(t)
	auth := serviceAuth(t, raw)
	sa, _ := parseServiceAccount(raw)
	for _, body := range []string{
		string(mustServiceJSON(t, map[string]string{"private_key": sa.PrivateKey, "message": sa.PrivateKey})),
		`private_key="private-value" malformed`,
		sa.PrivateKey,
		string(mustServiceJSON(t, map[string]string{"message": sa.PrivateKey})),
	} {
		text := safeBody([]byte(body), auth.secretValues()...)
		if strings.Contains(text, "private-value") || strings.Contains(text, "BEGIN PRIVATE KEY") || !strings.Contains(text, "[redacted]") {
			t.Fatal("private key was exposed")
		}
	}
	redacted, err := json.Marshal(Redact(map[string]string{"private_key": sa.PrivateKey, "copy": sa.PrivateKey}))
	if err != nil || strings.Contains(string(redacted), "BEGIN PRIVATE KEY") {
		t.Fatal("private key field was not redacted")
	}
}

func mustServiceJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func checkPortalSessionKeyRedaction(t *testing.T) {
	portal := &Portal{Org: "org-key", SessionKey: "browser-session-secret"}
	text, err := json.Marshal(Redact(portal))
	if err != nil || strings.Contains(string(text), portal.SessionKey) || !strings.Contains(string(text), "[redacted]") {
		t.Fatal("Portal JSON exposed the session key")
	}
	for _, body := range []string{
		`{"session_key":"response-session-secret","message":"response-session-secret"}`,
		`session_key="response-session-secret" malformed body`,
	} {
		if text := safeBody([]byte(body)); strings.Contains(text, "response-session-secret") || !strings.Contains(text, "[redacted]") {
			t.Fatal("response session key field was not scrubbed")
		}
	}
}

func checkCoralKeyRedaction(t *testing.T) {
	for _, status := range []int{400, 404, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			auth := coralAuth()
			code := "insufficient_credits"
			if status == 404 {
				code = "model_retired"
			}
			var logs bytes.Buffer
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Ratelimit-Reason", auth.APIKey)
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"error":{"code":%q,"message":%q}}`, code, "denied "+auth.APIKey)
			}))
			defer server.Close()
			opts := CoralOptions()
			opts.URL = server.URL
			opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
			_, err := NewClient(auth, opts).Complete(context.Background(), Request{})
			if err == nil {
				t.Fatal("expected rejection")
			}
			if strings.Contains(err.Error()+logs.String(), auth.APIKey) || !strings.Contains(err.Error(), "[redacted]") {
				t.Fatalf("error=%v logs=%s", err, logs.String())
			}
			if status == 429 && !strings.Contains(logs.String(), "[redacted]") {
				t.Fatal("rate limit log was not scrubbed")
			}
		})
	}
}

func checkNoTokenInErrors(t *testing.T) {
	var logs bytes.Buffer
	auth := testAuth()
	auth.path = filepath.Join(t.TempDir(), "auth.json")
	if err := saveAuth(auth); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"test-access","refresh_token":"test-refresh","expires_in":3600}`))
			return
		}
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"test-access test-refresh test-id","code":"secret-code","access_token":"echo-access","refresh_token":"echo-refresh"}`))
	}))
	defer s.Close()
	client := NewClient(auth, Options{URL: s.URL, TokenURL: s.URL + "/token", Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	_, err := client.Complete(context.Background(), Request{})
	if err == nil {
		t.Fatal("expected rejection")
	}
	for _, secret := range []string{"test-access", "test-refresh", "test-id", "secret-code", "echo-access", "echo-refresh"} {
		if strings.Contains(err.Error()+logs.String(), secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
}

func checkInFlightCredentialsAreRedactedAfterConcurrentRefresh(t *testing.T) {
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
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			ctx, cancel := authTestContext(t)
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
			awaitSignal(t, ctx, started, "in-flight request handler to start")
			err := auth.Refresh(ctx, client)
			unblock()
			if err != nil {
				t.Fatal(err)
			}
			message := <-outcome
			if ctx.Err() != nil {
				t.Fatalf("test context ended before redaction assertions: %v", ctx.Err())
			}
			if strings.Contains(message+logs.String(), "test-access") {
				t.Fatal("request credential leaked after concurrent refresh")
			}
			if !strings.Contains(message+logs.String(), "[redacted]") {
				t.Fatal("redaction path not exercised")
			}
		})
	}
}

func checkStreamErrorIsScrubbed(t *testing.T) {
	t.Run("readResponse", checkStreamScrubbed)
	t.Run("Complete", checkTrailerScrubbed)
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

func (r streamErrorReader) Read([]byte) (int, error) { return 0, errors.New(r.message) }

type streamErrorReader struct{ message string }

func checkTrailerScrubbed(t *testing.T) {
	calls := 0
	token := testAuth().AccessToken
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(buffer, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\nbad trailer %s\r\n\r\n", len(partialStream), partialStream, token)
		if err := buffer.Flush(); err != nil {
			t.Error(err)
		}
	})
	var logs bytes.Buffer
	client.opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := client.Complete(context.Background(), Request{RunID: "42"})
	if calls != 6 || len(*waits) != 5 || !reflect.DeepEqual(got, Response{}) || !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrStreamBroken) {
		t.Fatalf("calls %d waits %v response %+v error %v", calls, *waits, got, err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(logs.String(), token) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error %v logs %s", err, logs.String())
	}
	checkBrokenLogs(t, logs.String(), 5)
}

func checkStreamScrubbed(t *testing.T) {
	client := NewClient(testAuth(), Options{})
	token := client.auth.AccessToken
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(streamErrorReader{message: "bad trailer " + token + " old-secret"})}
	_, err := client.readResponse(context.Background(), resp, []string{"old-secret"}, nil)
	if !errors.Is(err, ErrStreamBroken) || !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "old-secret") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatal(err)
	}
}
