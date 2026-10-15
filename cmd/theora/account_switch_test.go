package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func switchClient(p *fileProvider, key, endpoint string, decode func(io.Reader) (codex.Response, error)) {
	file := p.files[key]
	opts := codex.CodexOptions(file.auth)
	switch file.auth.Provider {
	case "xai":
		opts = codex.XAIOptions()
	case "claude":
		opts = claude.Options(file.auth)
	}
	opts.URL, opts.TokenURL = endpoint+"/model", endpoint+"/token"
	// No real quota endpoint; a usage stop query fails as unsupported here.
	opts.QuotaURL = ""
	opts.Now = func() time.Time { return p.now() }
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	opts.Decode = nil
	if decode != nil {
		opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) { return decode(r) }
	}
	opts.Logger = p.logger
	file.current = codex.NewClient(file.auth, opts)
}

func switchRequest() codex.Request {
	return codex.Request{Model: "fake-model", CacheKey: "same-key", RunID: "same-run", Items: []codex.Item{{Kind: "message", Role: "user", Text: "same-question"}}}
}

func sendCompleted(w http.ResponseWriter) {
	fmt.Fprint(w, "event: response.completed\ndata: {\"response\":{\"status\":\"completed\"}}\n\n")
}

func sendFailed(w http.ResponseWriter, code, detail string) {
	fmt.Fprintf(w, "event: response.failed\ndata: {\"response\":{\"error\":{\"code\":%q,\"message\":%q}}}\n\n", code, detail)
}

func assertSwitchSuccess(t *testing.T, p *fileProvider) {
	result, err := p.Complete(context.Background(), switchRequest())
	if err != nil || result.Status != "completed" {
		t.Fatal("same request did not succeed", result, err)
	}
}

func assertAccountCalls(t *testing.T, got, want []string) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("accounts called %v, want %v", got, want)
	}
}

// A usage 429 switches within the same request. A 100% header window keeps
// the account skipped until its reset; a body without windows is transient
// and only this request avoids the account. Neither writes accounts.state.
func TestFileProviderSwitchesOnExhausted(t *testing.T) {
	t.Parallel()
	for _, explicit := range []bool{true, false} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			var calls []string
			var p *fileProvider
			first := true
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
				calls = append(calls, key)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "same-question") || !strings.Contains(string(body), "fake-model") || r.Header.Get("session_id") != "same-key" {
					t.Error("switch changed the request", string(body))
				}
				if key == "codex" && first {
					first = false
					if explicit {
						writeFullWindow(w, "codex", p.now().Add(time.Hour))
					}
					w.WriteHeader(429)
					fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p = newAccountProvider(t, "codex", srv.URL)
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, nil)
			}
			assertSwitchSuccess(t, p)
			assertSwitchSuccess(t, p)
			want := []string{"codex", "codex-2", "codex-2"}
			if !explicit {
				want[2] = "codex"
			}
			assertAccountCalls(t, calls, want)
			state := readStateFile(t, p.statePath)
			if state.Accounts["codex"].State == "exhausted" || state.Accounts["codex"].Until != "" || state.Accounts[want[2]].State != "active" {
				t.Fatal("usage stop wrote a cooldown or lost the active state", state)
			}
			if !explicit {
				return
			}
			reset := p.now().Add(time.Hour)
			p.now = func() time.Time { return reset }
			assertSwitchSuccess(t, p)
			assertAccountCalls(t, calls, []string{"codex", "codex-2", "codex-2", "codex"})
		})
	}
}

func TestFileProviderSwitchesOnRejected(t *testing.T) {
	t.Parallel()
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) { checkRejectedSwitch(t, refresh) })
	}
}

func checkRejectedSwitch(t *testing.T, refresh bool) {
	var calls []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/token" {
			w.WriteHeader(503) // Even a refresh outage rejects just this account.
			return
		}
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			w.WriteHeader(400)
			fmt.Fprint(w, "A rejected")
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	if refresh {
		writeProviderLogin(t, p.files["codex"].path, "codex", "codex", p.now().Add(-time.Minute), p.now().Add(time.Hour))
	}
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	assertSwitchSuccess(t, p)
	want := []string{"codex", "codex-2", "codex-2"}
	if refresh {
		want = want[1:]
	}
	assertAccountCalls(t, calls, want)
	if readStateFile(t, p.statePath).Accounts["codex"].State != "rejected" {
		t.Fatal("A not rejected")
	}
	project := filepath.Dir(filepath.Dir(p.dir))
	p = newFileProviderAt(project, nil, p.now)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	for _, key := range []string{"codex", "codex-2"} {
		if key == "codex-2" {
			p.files[key] = &providerFile{path: filepath.Join(p.dir, "codex-auth-2.json")}
		}
		if _, err := p.loadClient("codex", p.files[key]); err != nil {
			t.Fatal(err)
		}
		p.files[key].checked = p.now()
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	if refresh {
		assertAccountCalls(t, calls, []string{"codex-2", "codex-2", "codex-2"})
		if !reflect.DeepEqual(paths, []string{"/token", "/model", "/model", "/token", "/model"}) {
			t.Fatal("refresh not retried after restart", paths)
		}
	} else {
		assertAccountCalls(t, calls, []string{"codex", "codex-2", "codex-2", "codex", "codex-2"})
	}
}

func TestFileProviderSwitchesOnFailedStream(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"usage_limit_reached", "rate_limit_exceeded", "insufficient_quota", "invalid_model", "context_length_exceeded"} {
		for _, both := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", code, both), func(t *testing.T) { checkFailedSwitch(t, code, both) })
		}
	}
}

func checkFailedSwitch(t *testing.T, code string, both bool) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			sendFailed(w, code, "A failed")
		} else if both {
			sendFailed(w, "B_error", "B failed")
		} else {
			sendCompleted(w)
		}
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	result, err := p.Complete(context.Background(), switchRequest())
	if code == "context_length_exceeded" {
		assertAccountCalls(t, calls, []string{"codex"})
		if err != nil || result.ErrorCode != code || len(readStateFile(t, p.statePath).Accounts) != 0 {
			t.Fatal("context exception changed", result, err)
		}
		return
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
	state := readStateFile(t, p.statePath)
	// A usage failed response is a quota stop and never writes accounts.state.
	want := ""
	if code == "invalid_model" {
		want = "rejected"
	}
	if state.Accounts["codex"].State != want {
		t.Fatal("failed response not classified", state)
	}
	assertFailedResult(t, result, err, both, want)
}

func assertFailedResult(t *testing.T, result codex.Response, err error, both bool, want string) {
	if !both {
		if err != nil || result.Status != "completed" {
			t.Fatal("B response missing", result, err)
		}
	} else if want == "" {
		// The query is unsupported in this fixture, so no reset is known.
		var exhausted *codex.ErrAccountExhausted
		if !errors.As(err, &exhausted) || !exhausted.Until.IsZero() || result.Status == "failed" {
			t.Fatal("remaining usage block lost", result, err)
		}
	} else if err != nil || result.ErrorCode != "B_error" || result.Error != "B failed" {
		t.Fatal("last failed response lost", result, err)
	}
}

func TestFileProviderNoUsableAccount(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"mixed", "all-exhausted", "all-rejected", "unavailable"} {
		t.Run(mode, func(t *testing.T) { checkNoAccount(t, mode) })
	}
}

func checkNoAccount(t *testing.T, mode string) {
	var calls []string
	var p *fileProvider
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		sendNoAccount(w, mode, key, p.now())
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	_, err := p.Complete(context.Background(), switchRequest())
	switch mode {
	case "unavailable":
		if !errors.Is(err, codex.ErrProviderUnavailable) {
			t.Fatal("5xx classification", calls, err)
		}
		assertAccountCalls(t, calls, []string{"codex", "codex", "codex", "codex", "codex", "codex"})
		return
	case "all-rejected":
		var rejected *codex.ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Body != "codex-2 rejected" || rejected.Status != 400 {
			t.Fatal("last rejection missing", err)
		}
	default:
		var exhausted *codex.ErrAccountExhausted
		delay := time.Hour
		if mode == "all-exhausted" {
			delay = 20 * time.Minute
		}
		if !errors.As(err, &exhausted) || !exhausted.Until.Equal(p.now().Add(delay)) {
			t.Fatal("earliest exhaustion missing", err)
		}
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
	_, err = p.Complete(context.Background(), switchRequest())
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
	if mode == "all-rejected" {
		assertProviderBody(t, err, "not logged in to codex; run theora login --provider codex")
	} else {
		var exhausted *codex.ErrAccountExhausted
		if !errors.As(err, &exhausted) {
			t.Fatal("no-attempt exhaustion missing", err)
		}
	}
}

func sendNoAccount(w http.ResponseWriter, mode, key string, now time.Time) {
	switch {
	case mode == "unavailable":
		w.WriteHeader(503)
	case mode == "all-exhausted" || (mode == "mixed" && key == "codex"):
		delay := time.Hour
		if key == "codex-2" {
			delay = 20 * time.Minute
		}
		writeFullWindow(w, "codex", now.Add(delay))
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
	default:
		w.WriteHeader(400)
		fmt.Fprint(w, key+" rejected")
	}
}

func TestFileProviderKeepsOtherErrors(t *testing.T) {
	t.Parallel()
	arbitrary := errors.New("decode broke")
	for _, failure := range []error{context.Canceled, context.DeadlineExceeded, codex.ErrContextOverflow, arbitrary} {
		t.Run(failure.Error(), func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Header.Get("Authorization"))
				fmt.Fprint(w, "data")
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, func(io.Reader) (codex.Response, error) { return codex.Response{}, failure })
			}
			_, err := p.Complete(context.Background(), switchRequest())
			if !errors.Is(err, failure) || len(readStateFile(t, p.statePath).Accounts) != 0 {
				t.Fatal("other error reclassified", err)
			}
			assertAccountCalls(t, calls, []string{"Bearer codex-access"})
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err = p.Complete(ctx, switchRequest())
			if !errors.Is(err, context.Canceled) {
				t.Fatal("cancel changed", err)
			}
			assertAccountCalls(t, calls, []string{"Bearer codex-access"})
		})
	}
}

func TestAccountSwitchDetailScrub(t *testing.T) {
	t.Parallel()
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			detail := "codex-access codex-refresh access_token=alien-token id_token=hidden-id code_verifier=hidden-verifier\nBearer foreign-token " + strings.Repeat("한", 220)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "Bearer codex-access" {
					if stream {
						sendFailed(w, "invalid_model", detail)
					} else {
						w.WriteHeader(400)
						fmt.Fprint(w, detail)
					}
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, nil)
			}
			assertSwitchSuccess(t, p)
			state := readStateFile(t, p.statePath)
			reason := state.Accounts["codex"].Reason
			if len([]rune(reason)) != 200 || strings.Contains(reason, "\n") {
				t.Fatal("detail not single line first 200 characters", reason)
			}
			for _, secret := range []string{"codex-access", "codex-refresh", "alien-token", "foreign-token", "hidden-id", "hidden-verifier"} {
				if strings.Contains(logs.String()+readFileString(t, p.statePath), secret) {
					t.Fatal("secret leaked", secret)
				}
			}
			for _, field := range []string{`"level":"INFO"`, `"msg":"provider account switch"`, `"provider":"codex"`, `"from":"codex"`, `"to":"codex-2"`, `"reason":"rejected"`} {
				if !strings.Contains(logs.String(), field) {
					t.Fatal("switch log missing field", field, logs.String())
				}
			}
			if !strings.Contains(logs.String(), `"level":"WARN"`) || !strings.Contains(logs.String(), "wake after provider account switch") {
				t.Fatal("wake failure not warned", logs.String())
			}
		})
	}
}
