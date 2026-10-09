package claude

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudeModelIDs(t *testing.T) {
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-token", UserAgent: "claude-cli/test", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("anthropic-version") != "2023-06-01" || !strings.Contains(r.Header.Get("anthropic-beta"), "oauth-2025-04-20") || r.Header.Get("User-Agent") != "claude-cli/test" {
			t.Error(r.Method, r.Header)
		}
		w.Write([]byte(`{"data":[{"id":"claude-opus-5-5"},{"id":"claude-sonnet-5-5"}]}`))
	}))
	defer server.Close()
	opts := Options(auth)
	if opts.ModelsURL != "https://api.anthropic.com/v1/models?limit=100" {
		t.Fatal(opts.ModelsURL)
	}
	opts.ModelsURL, opts.NoRefresh = server.URL, true
	ids, err := codex.NewClient(auth, opts).ModelIDs(context.Background())
	if err != nil || !reflect.DeepEqual(ids, []string{"claude-opus-5-5", "claude-sonnet-5-5"}) {
		t.Fatal(ids, err)
	}
}
