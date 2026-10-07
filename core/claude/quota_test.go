package claude

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestClaudeQuotaDecodesLimits(t *testing.T) {
	data, err := os.ReadFile("testdata/usage.json")
	if err != nil {
		t.Fatal(err)
	}
	auth := &codex.Auth{Provider: "claude", AccessToken: "test-access", UserAgent: "claude-cli/test", ExpiresAt: time.Now().Add(time.Hour)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "claude-cli/test" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("wrong quota headers")
		}
		w.Write(data)
	}))
	defer srv.Close()
	opts := Options(auth)
	if opts.QuotaURL != "https://api.anthropic.com/api/oauth/usage" {
		t.Fatal(opts.QuotaURL)
	}
	opts.QuotaURL = srv.URL
	q, err := codex.NewClient(auth, opts).Quota(context.Background())
	if err != nil || len(q.Windows) != 3 {
		t.Fatalf("%+v %v", q, err)
	}
	for i, label := range []string{"5h", "1주", "1주 · Fable"} {
		w := q.Windows[i]
		if w.Label != label || w.UsedPercent != []float64{9, 49, 82}[i] || w.Severity != []string{"normal", "normal", "warning"}[i] || w.ResetsAt.IsZero() {
			t.Fatal(w)
		}
	}
}

func TestClaudeQuotaFromHeaders(t *testing.T) {
	h := make(http.Header)
	for i, key := range []string{"5h", "7d", "7d_oi"} {
		prefix := "anthropic-ratelimit-unified-" + key
		h.Set(prefix+"-utilization", []string{"0.09", "0.49", "0.82"}[i])
		h.Set(prefix+"-reset", "1791374400")
		h.Set(prefix+"-status", []string{"allowed", "allowed", "allowed_warning"}[i])
	}
	h.Set("anthropic-ratelimit-unified-7d_oi-surpassed-threshold", "0.75")
	hook := Options(nil).QuotaFromHeaders
	q, ok := hook(h)
	if !ok || len(q.Windows) != 3 {
		t.Fatal(q, ok)
	}
	for i, label := range []string{"5h", "1주", "1주 · Fable"} {
		w := q.Windows[i]
		if w.Label != label || w.UsedPercent != []float64{9, 49, 82}[i] || w.ResetsAt.Unix() != 1791374400 || w.Severity != []string{"normal", "normal", "warning"}[i] {
			t.Fatal(w)
		}
	}
	if _, ok := hook(http.Header{}); ok {
		t.Fatal("empty header changed quota")
	}
	h.Set("anthropic-ratelimit-unified-7d_oi-utilization", "NaN")
	h.Set("anthropic-ratelimit-unified-5h-status", "denied")
	q, _ = hook(h)
	if len(q.Windows) != 2 || q.Windows[0].Severity != "denied" {
		t.Fatal(q)
	}
}
