//theora:reads core/codex/testdata/**

package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"fmt"
	"io"

	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	"strings"
	"testing"
	"time"
)

func authJWT(account string) string {
	return "header." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"https://api.openai.com/auth":{"chatgpt_account_id":%q}}`, account))) + ".signature"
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

func quotaAuth(t *testing.T, provider string) *Auth {
	a := &Auth{Provider: provider, AccessToken: "test-access", RefreshToken: "test-refresh", AccountID: "test-account", ExpiresAt: time.Now().Add(time.Hour), path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(a); err != nil {
		t.Fatal(err)
	}
	return a
}

func coralAuth() *Auth {
	return &Auth{Provider: "coral", APIKey: "cb-test-secret-key-1234"}
}

type portalCall struct {
	Path, Cookie, Authorization, Organization, Accept string
}

func portalServer(t *testing.T, respond func(http.ResponseWriter, *http.Request)) (*httptest.Server, *[]portalCall) {
	calls := new([]portalCall)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, portalCall{Path: r.URL.Path, Cookie: r.Header.Get("Cookie"), Authorization: r.Header.Get("Authorization"), Organization: r.Header.Get("OpenAI-Organization"), Accept: r.Header.Get("Accept")})
		respond(w, r)
	}))
	t.Cleanup(server.Close)
	return server, calls
}

func testAuth() *Auth {
	return &Auth{AccessToken: "test-access", RefreshToken: "test-refresh", IDToken: "test-id", AccountID: "acct", ExpiresAt: time.Now().Add(time.Hour)}
}

func respondText(t *testing.T, w http.ResponseWriter) {
	raw, err := os.ReadFile("testdata/text.sse")
	if err != nil {
		t.Error(err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Write(raw)
}

const partialStream = "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"partial\"}]}}\n\n"

func checkBrokenLogs(t *testing.T, text string, count int) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != count {
		t.Fatalf("logs %s", text)
	}
	for i, line := range lines {
		var entry struct {
			Level, Msg, Run, Cause string
			Try                    int
			Delay                  time.Duration
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Level != "INFO" || entry.Msg != "model stream broken; retrying" || entry.Run != "42" || entry.Try != i+1 || entry.Delay != time.Duration(2<<i)*time.Second || entry.Cause == "" {
			t.Fatalf("log %+v", entry)
		}
		if count == 5 && !strings.Contains(entry.Cause, "[redacted]") {
			t.Fatalf("cause %q", entry.Cause)
		}
	}
}

func codexKeyAuth() *Auth {
	return &Auth{Provider: "codex", APIKey: "openai-test-secret-key-1234"}
}

func checkCodexCredentialRequests(t *testing.T) {
	var bodies [][]byte
	for _, key := range []bool{false, true} {
		t.Run(fmt.Sprint("key=", key), func(t *testing.T) {
			auth := testAuth()
			endpoint, path, bearer := "https://chatgpt.com/backend-api/codex/responses", "/backend-api/codex/responses", auth.AccessToken
			if key {
				auth = codexKeyAuth()
				endpoint, path, bearer = "https://api.openai.com/v1/responses", "/v1/responses", auth.APIKey
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "POST" || r.URL.Path != path || r.Header.Get("Authorization") != "Bearer "+bearer {
					t.Error("incorrect Codex request target or authentication")
				}
				for name, value := range map[string]string{"ChatGPT-Account-ID": "acct", "OpenAI-Beta": "responses=experimental", "Originator": "codex_cli_rs", "session_id": "5e1ecee06a7fc06f305ae5c12acfe7a7f67b8ece7af76932ed3afab00c3c6921"} {
					if key {
						if len(r.Header.Values(name)) != 0 {
							t.Errorf("unexpected key header %s", name)
						}
					} else if r.Header.Get(name) != value {
						t.Errorf("OAuth header changed: %s", name)
					}
				}
				if (r.UserAgent() == "codex_cli_rs") == key || r.Header.Get("x-api-key") != "" || r.Header.Get("OpenAI-Organization") != "" || r.Header.Get("OpenAI-Project") != "" {
					t.Error("incorrect credential-specific headers")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				bodies = append(bodies, body)
				w.Write([]byte("event: response.completed\ndata: {\"response\":{}}\n\n"))
			}))
			defer server.Close()
			opts := CodexOptions(auth)
			if opts.URL != endpoint {
				t.Fatal("incorrect Codex endpoint", opts.URL)
			}
			opts.URL = server.URL + path
			result, err := NewClient(auth, opts).Complete(context.Background(), Request{Model: "m", Instructions: "instructions", CacheKey: "cache", Effort: "high", ServiceTier: "priority", Items: []Item{{Kind: "message", Role: "user", Text: "hi"}}})
			if err != nil || result.Status != "completed" || calls != 1 {
				t.Fatalf("calls=%d result=%+v err=%v", calls, result, err)
			}
		})
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatal("key and OAuth request bodies differ")
	}
}

func checkKeyFiles(t *testing.T) {
	for _, tc := range []struct {
		provider, name, fields string
		invalid                bool
	}{
		{"codex", "key", `"api_key":"openai-test-secret-key-1234"`, false},
		{"codex", "mixed", `"api_key":"openai-test-secret-key-1234","access_token":"access"`, true},
		{"coral", "key", `"api_key":"cb-test-secret-key-1234"`, false},
		{"coral", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"coral", "mixed", `"api_key":"cb-test-secret-key-1234","access_token":"access"`, true},
		{"coral", "workspace", `"api_key":"cb-test-secret-key-1234","workspace_id":"wrkspc_abc"`, true},
		{"hive", "key", `"api_key":"hive-test-secret-key-1234"`, false},
		{"hive", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"hive", "mixed", `"api_key":"hive-test-secret-key-1234","access_token":"access"`, true},
		{"tokenharbor", "key", `"api_key":"th-test-secret-key-1234"`, false},
		{"tokenharbor", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"tokenharbor", "mixed", `"api_key":"th-test-secret-key-1234","access_token":"access"`, true},
	} {
		t.Run(tc.provider+"/"+tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, []byte(`{"provider":"`+tc.provider+`",`+tc.fields+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if tc.invalid {
				if !errors.Is(err, ErrAuthFileInvalid) || auth != nil {
					t.Fatalf("auth=%v err=%v", auth, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !auth.IsAPIKey() || auth.DisplayName(tc.provider) != "API 키 …1234" {
				t.Fatal("key identity lost")
			}
		})
	}
}

func checkKeyCreditError(t *testing.T, err error, status int, outcome, key string) {
	t.Helper()
	if outcome == "rejected" {
		var rejected *ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != status || errors.Is(err, ErrProviderUnavailable) || strings.Contains(rejected.Body, key) {
			t.Fatalf("credential rejection not safely classified: %v", err)
		}
		return
	}
	var exhausted *ErrCreditExhausted
	if !errors.As(err, &exhausted) || exhausted.Status != status || !errors.Is(err, ErrProviderUnavailable) ||
		strings.Contains(exhausted.Body, key) || !strings.Contains(exhausted.Body, "[redacted]") {
		t.Fatalf("credit exhaustion not safely classified: %v", err)
	}
}

func serviceOK(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		fmt.Fprint(w, `{"publisherModels":[]}`)
		return
	}
	fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\"}]}\n\n")
}

type quotaTransport func(*http.Request) (*http.Response, error)

func (f quotaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
