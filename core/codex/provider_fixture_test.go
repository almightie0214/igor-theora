package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"fmt"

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
	Path, Cookie, Authorization, Accept string
}

func portalServer(t *testing.T, respond func(http.ResponseWriter, *http.Request)) (*httptest.Server, *[]portalCall) {
	calls := new([]portalCall)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, portalCall{Path: r.URL.Path, Cookie: r.Header.Get("Cookie"), Authorization: r.Header.Get("Authorization"), Accept: r.Header.Get("Accept")})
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

type quotaTransport func(*http.Request) (*http.Response, error)

func (f quotaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
