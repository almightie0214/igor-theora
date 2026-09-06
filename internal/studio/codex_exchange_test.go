package studio

import (
	"context"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCodexExchangeBoundsAndRedirect(t *testing.T) {
	var forwarded atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer destination.Close()
	for _, mode := range []string{"redirect", "oversized", "malformed", "failure"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch mode {
				case "redirect":
					http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
				case "oversized":
					_, _ = w.Write([]byte(strings.Repeat("x", 32769)))
				case "malformed":
					_, _ = w.Write([]byte(`{"access_token":`))
				case "failure":
					w.WriteHeader(503)
				}
			}))
			defer server.Close()
			t.Setenv("HTTP_PROXY", destination.URL)
			e := codexExchange{endpoint: server.URL, keys: map[string]*rsa.PublicKey{}}
			if _, err := e.exchange(context.Background(), "code", "verifier", "redirect"); err == nil {
				t.Fatal("invalid response accepted")
			}
			if calls.Load() != 1 || forwarded.Load() != 0 {
				t.Fatal("redirect/proxy/retry")
			}
		})
	}
}
