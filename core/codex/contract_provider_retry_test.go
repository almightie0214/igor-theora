package codex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"

	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProviderRetry(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SentAuthResults", checkSentAuthResults},
		{"OptionsReject", checkOptionsReject},
		{"RetryPolicy", checkRetryPolicy},
		{"CoralRejections", checkCoralRejections},
		{"BrokenStreamRetries", checkBrokenStreamRetries},
		{"TerminalFailedStreamIsNotRetried", checkTerminalFailedStreamIsNotRetried},
		{"OverloadedFailedStreamRetries", checkOverloadedFailedStreamRetries},
		{"ModelUnsupportedIsNotRejected", checkModelUnsupportedIsNotRejected},
		{"ConnectionFailureAndCancelledBackoff", checkConnectionFailureAndCancelledBackoff},
		{"RefreshSingleSend", checkRefreshSingleSend},
		{"BrokenStreamAfterUsage", checkBrokenStreamAfterUsage},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSentAuthResults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		failed bool
	}{
		{"completed", 200, false},
		{"failed", 200, true},
		{"bad request", 400, false},
		{"key rejected", 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSentAuthResult(t, tc.status, tc.failed)
		})
	}
}

type sentAuthResult struct {
	response Response
	err      error
}

func checkSentAuthResult(t *testing.T, status int, failed bool) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	path := filepath.Join(t.TempDir(), "auth.json")
	old := &Auth{Provider: "coral", APIKey: "first-secret-key", path: path}
	if err := saveAuth(old); err != nil {
		t.Fatal(err)
	}
	oldStamp := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, oldStamp, oldStamp); err != nil {
		t.Fatal(err)
	}
	auth, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer first-secret-key" {
			t.Error("request used the wrong credential")
		}
		close(arrived)
		select {
		case <-release:
		case <-ctx.Done():
			return
		}
		w.WriteHeader(status)
		if failed {
			fmt.Fprint(w, failedEvent("invalid_request", "first-secret-key"))
		} else if status == 200 {
			respondText(t, w)
		} else {
			fmt.Fprint(w, "rejected first-secret-key")
		}
	}))
	defer server.Close()
	defer cancel()
	client := NewClient(auth, Options{URL: server.URL})
	version := uint64(19)
	req := Request{Model: "m", SettingsVersion: &version}
	done := make(chan sentAuthResult, 1)
	go func() {
		result, err := client.Complete(ctx, req)
		done <- sentAuthResult{result, err}
	}()
	select {
	case <-arrived:
	case early := <-done:
		t.Fatalf("request ended before sending: %v", early.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	next := &Auth{Provider: "coral", APIKey: "second-secret-key", path: path}
	if err := saveAuth(next); err != nil {
		t.Fatal(err)
	}
	if err := auth.Reload(); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case got := <-done:
		want := fmt.Sprintf("%x", sha256.Sum256([]byte("first-secret-key\x00")))
		assertSentAuthResult(t, req, got, want, oldStamp, status, failed)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func assertSentAuthResult(t *testing.T, req Request, got sentAuthResult, want string, stamp time.Time, status int, failed bool) {
	revision := want
	if status == http.StatusOK && !failed {
		revision = ""
	}
	if got.response.AuthRevision != revision || !got.response.AuthStamp.Equal(stamp) {
		t.Fatalf("result did not retain sent credential identity: stamp=%v", got.response.AuthStamp)
	}
	if status >= 400 {
		var rejected *ErrProviderRejected
		if !errors.As(got.err, &rejected) || rejected.Status != status || rejected.AuthRevision != want || !rejected.AuthStamp.Equal(stamp) {
			t.Fatalf("rejection did not retain sent credential identity: %v", got.err)
		}
		assertPrivateAuth(t, rejected, want, stamp)
		for _, private := range []string{want, stamp.Format(time.RFC3339), "first-secret-key", "second-secret-key"} {
			if strings.Contains(got.err.Error(), private) {
				t.Fatal("internal request identity or secret leaked in error")
			}
		}
	} else if got.err != nil || (got.response.Status == "failed") != failed {
		t.Fatalf("unexpected response status=%q err=%v", got.response.Status, got.err)
	}
	got.response.AuthUses = []AuthUse{{File: "private-auth-file", Stamp: stamp}}
	assertPrivateAuth(t, got.response, want, stamp)
	assertPrivateAuth(t, req, want, stamp)
}

func assertPrivateAuth(t *testing.T, value any, revision string, stamp time.Time) {
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"AuthRevision", "AuthStamp", "AuthUses", "SettingsVersion", "private-auth-file", revision, stamp.Format(time.RFC3339), "first-secret-key", "second-secret-key"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("internal request identity or secret was serialized")
		}
	}
}

func checkRefreshSingleSend(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"unauthorized", 401, ""},
		{"timeout", 408, ""},
		{"rate limit", 429, ""},
		{"unavailable", 503, ""},
		{"overloaded", 200, "server_is_overloaded"},
		{"server error", 200, "server_error"},
		{"connection failure", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, tokens := 0, 0
			client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokens++
					fmt.Fprint(w, `{"access_token":"next", "expires_in":3600}`)
					return
				}
				calls++
				w.WriteHeader(tc.status)
				if tc.code != "" {
					fmt.Fprint(w, failedEvent(tc.code, "busy"))
				}
			})
			client.opts.TokenURL = client.opts.URL + "/token"
			if tc.status == 0 {
				client.http.Transport = quotaTransport(func(*http.Request) (*http.Response, error) {
					calls++
					return nil, errors.New("connection failed")
				})
			}
			got, err := client.Complete(context.Background(), Request{Model: "m", Refresh: true})
			if calls != 1 || tokens != 0 || len(*waits) != 0 {
				t.Fatalf("calls=%d tokens=%d waits=%v", calls, tokens, *waits)
			}
			if tc.code != "" {
				if err != nil || got.Status != "failed" || got.ErrorCode != tc.code || got.Usage.Input != 9 {
					t.Fatalf("response=%+v err=%v", got, err)
				}
			} else if err == nil {
				t.Fatalf("missing failure: %+v", got)
			}
		})
	}
}

func checkBrokenStreamAfterUsage(t *testing.T) {
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprintf("refresh=%t", refresh), func(t *testing.T) {
			calls := 0
			client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					fmt.Fprint(w, "data: {\"usage\":{\"prompt_tokens\":9,\"prompt_tokens_details\":{\"cached_tokens\":9}}}\n\n")
					return
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":21}}\n\ndata: [DONE]\n\n")
			})
			client.opts.Decode = decodeCompletions
			got, err := client.Complete(context.Background(), Request{Model: "m", Refresh: refresh})
			if refresh {
				if calls != 1 || len(*waits) != 0 || !errors.Is(err, ErrStreamBroken) || got.Usage.Input != 9 || got.Usage.CachedInput != 9 {
					t.Fatalf("calls=%d waits=%v response=%+v err=%v", calls, *waits, got, err)
				}
			} else if calls != 2 || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second}) || err != nil || got.Status != "completed" || got.Usage.Input != 21 {
				t.Fatalf("calls=%d waits=%v response=%+v err=%v", calls, *waits, got, err)
			}
		})
	}
}

func checkRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		status, failures, calls int
		want                    []time.Duration
	}{
		{"429 then success", 429, 2, 3, []time.Duration{2 * time.Second, 4 * time.Second}},
		{"503 exhausted", 503, 6, 6, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}},
		{"400 immediate", 400, 1, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls <= tc.failures {
					w.WriteHeader(tc.status)
					return
				}
				respondText(t, w)
			}))
			defer s.Close()
			var waits []time.Duration
			_, err := NewClient(testAuth(), Options{URL: s.URL, Wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}).Complete(context.Background(), Request{})
			if calls != tc.calls || !reflect.DeepEqual(waits, tc.want) {
				t.Fatalf("calls %d delays %v", calls, waits)
			}
			switch tc.status {
			case 429:
				if err != nil {
					t.Fatal(err)
				}
			case 503:
				if !errors.Is(err, ErrProviderUnavailable) {
					t.Fatal(err)
				}
			case 400:
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != 400 {
					t.Fatal(err)
				}
			}
		})
	}
}

func checkCoralRejections(t *testing.T) {
	for _, tc := range []struct {
		code        string
		status      int
		unsupported bool
	}{
		{"model_retired", 404, true},
		{"model_not_accepted", 404, true},
		{"not_found", 404, false},
		{"invalid_api_key", 401, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			calls, waits := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"error":{"code":%q}}`, tc.code)
			}))
			defer server.Close()
			opts := CoralOptions()
			opts.URL, opts.TokenURL, opts.ModelsURL = server.URL, server.URL+"/token", server.URL+"/models"
			opts.Wait = func(context.Context, time.Duration) error { waits++; return nil }
			client := NewClient(coralAuth(), opts)
			_, err := client.Complete(context.Background(), Request{})
			var unsupported *ErrModelUnsupported
			var rejected *ErrProviderRejected
			if tc.unsupported {
				if !errors.As(err, &unsupported) || unsupported.Status != 404 {
					t.Fatal(err)
				}
			} else if !errors.As(err, &rejected) || rejected.Status != tc.status {
				t.Fatal(err)
			}
			wantCalls := 1
			if tc.status == 401 {
				client.opts.NoRefresh = true
				wantCalls = 2
				if rejected.Body != "coral API key rejected" {
					t.Fatal(rejected)
				}
				_, err = client.ListedModels(context.Background())
				if !errors.As(err, &rejected) || rejected.Status != 401 || rejected.Body != "coral API key rejected" {
					t.Fatal(err)
				}
			}
			if calls != wantCalls || waits != 0 {
				t.Fatalf("calls=%d waits=%d", calls, waits)
			}
		})
	}
}

func checkBrokenStreamRetries(t *testing.T) {
	t.Run("completed", checkBrokenThenCompleted)
	t.Run("limit", checkBrokenLimit)
	t.Run("cancel", checkBrokenCancel)
}

func checkTerminalFailedStreamIsNotRetried(t *testing.T) {
	checkOtherFailedNoRetry(t)
}

func checkOverloadedFailedStreamRetries(t *testing.T) {
	t.Run("completed", func(t *testing.T) { checkOverloadedThenCompleted(t) })
	for _, code := range []string{"server_is_overloaded", "server_error"} {
		t.Run(code, func(t *testing.T) { checkOverloadedLimit(t, code) })
	}
	t.Run("other", func(t *testing.T) { checkOtherFailedNoRetry(t) })
}

func checkModelUnsupportedIsNotRejected(t *testing.T) {
	t.Run("unsupported", func(t *testing.T) { checkModelUnsupported(t) })
	t.Run("other 400", func(t *testing.T) { checkOtherBadRequest(t) })
}

func checkConnectionFailureAndCancelledBackoff(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := s.URL
	s.Close()
	delays := 0
	_, err := NewClient(testAuth(), Options{URL: address, Wait: func(context.Context, time.Duration) error { delays++; return nil }}).Complete(context.Background(), Request{})
	if !errors.Is(err, ErrProviderUnavailable) || delays != 5 {
		t.Fatalf("%v waits=%d", err, delays)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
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

func checkOtherFailedNoRetry(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, failedEvent("invalid_model", "bad model"))
	})
	got, err := client.Complete(context.Background(), Request{Model: "m"})
	if err != nil || calls != 1 || len(*waits) != 0 || got.Status != "failed" || got.ErrorCode != "invalid_model" || got.Error != "bad model" || got.Usage != (Usage{Input: 9, Output: 4, CachedInput: 2}) || len(got.Items) != 1 {
		t.Fatalf("calls %d waits %v response %+v err %v", calls, *waits, got, err)
	}
}

func failedEvent(code, message string) string {
	return fmt.Sprintf("event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"partial\"}]}}\n\nevent: response.failed\ndata: {\"response\":{\"error\":{\"code\":%q,\"message\":%q},\"usage\":{\"input_tokens\":9,\"output_tokens\":4,\"input_tokens_details\":{\"cached_tokens\":2}}}}\n\n", code, message)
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

func checkBrokenCancel(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, partialStream)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.opts.Wait = func(waitCtx context.Context, delay time.Duration) error {
		*waits = append(*waits, delay)
		if waitCtx != ctx {
			t.Error("Wait did not receive request context")
		}
		cancel()
		return wait(waitCtx, delay)
	}
	got, err := client.Complete(ctx, Request{})
	if !errors.Is(err, context.Canceled) || calls != 1 || len(*waits) != 1 || !reflect.DeepEqual(got, Response{}) {
		t.Fatalf("calls %d waits %v response %+v error %v", calls, *waits, got, err)
	}
}

func checkBrokenLimit(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, partialStream)
	})
	got, err := client.Complete(context.Background(), Request{})
	var rejected *ErrProviderRejected
	if calls != 6 || !reflect.DeepEqual(got, Response{}) || !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrStreamBroken) || errors.As(err, &rejected) {
		t.Fatalf("calls %d response %+v error %v", calls, got, err)
	}
	if !strings.Contains(err.Error(), "stream broken") || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}) {
		t.Fatalf("error %v waits %v", err, *waits)
	}
}

func checkBrokenThenCompleted(t *testing.T) {
	var bodies [][]byte
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		// Stream interruptions do not use Retry-After.
		w.Header().Set("Retry-After", "100")
		if len(bodies) == 1 {
			fmt.Fprint(w, partialStream)
			return
		}
		respondText(t, w)
	})
	var logs bytes.Buffer
	client.opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := client.Complete(context.Background(), Request{RunID: "42", Model: "m", Items: []Item{{Kind: "message", Role: "user", Text: "same"}}})
	if err != nil || got.Status != "completed" || len(got.Items) != 1 || got.Items[0].Text != "pong" || got.Usage != (Usage{Input: 21, Output: 2, CachedInput: 8}) {
		t.Fatalf("response %+v error %v", got, err)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, *waits)
	}
	checkBrokenLogs(t, logs.String(), 1)
}

func checkOptionsReject(t *testing.T) {
	hookErr := errors.New("fixture rejection")
	for _, tc := range []struct {
		name   string
		status int
		detail string
		stop   bool
	}{
		{"hook result", 404, "model_retired", true},
		{"declined unsupported", 400, "model is not supported", false},
		{"declined rejection", 403, "not allowed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(fmt.Sprintf("{\"error\":{\"code\":\"original-code\",\"message\":%q}}", tc.detail+" test-access"))
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); w.Write(raw) }))
			defer server.Close()
			opts := Options{URL: server.URL, Reject: func(status int, body []byte, message string) error {
				called = true
				if status != tc.status || !bytes.Equal(body, raw) {
					t.Error("hook lost raw status or body")
				}
				if strings.Contains(message, "original-code") || strings.Contains(message, "test-access") || !strings.Contains(message, "[redacted]") {
					t.Errorf("unsafe message: %s", message)
				}
				if tc.stop {
					return hookErr
				}
				return nil
			}}
			_, err := NewClient(testAuth(), opts).Complete(context.Background(), Request{})
			if !called {
				t.Fatal("Reject not called")
			}
			if tc.stop {
				if err != hookErr {
					t.Fatalf("hook error changed: %v", err)
				}
			} else if tc.status == 400 {
				var unsupported *ErrModelUnsupported
				if !errors.As(err, &unsupported) || unsupported.Status != 400 || strings.Contains(unsupported.Body, "test-access") {
					t.Fatal(err)
				}
			} else {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != tc.status || strings.Contains(rejected.Body, "test-access") {
					t.Fatal(err)
				}
			}
		})
	}
}
