package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestTriedUsageCounted(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{"success", "rejected", "exhausted", "last failed"} {
		t.Run(ending, func(t *testing.T) { checkChainTried(t, ending) })
	}
}

func checkChainTried(t *testing.T, ending string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		if strings.HasPrefix(key, "codex") {
			fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"invalid_model\",\"message\":\"denied\"},\"usage\":{\"input_tokens\":100,\"output_tokens\":7,\"input_tokens_details\":{\"cached_tokens\":20}},\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"must not enter conversation\"}]}]}}\n\n")
			return
		}
		switch ending {
		case "rejected":
			w.WriteHeader(400)
			fmt.Fprint(w, "xai rejected")
		case "exhausted":
			// A usage stop now needs a window at 100%; a bare 429 backs off.
			writeFullWindow(w, "xai", time.Time{})
			w.WriteHeader(429)
		default:
			sendCompleted(w)
		}
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	req := chainRequest()
	if ending == "last failed" {
		req.Fallback = nil
	}
	resp, err := p.Complete(context.Background(), req)
	want := 2
	if ending == "last failed" {
		want = 1
	}
	if len(resp.Tried) != want {
		t.Fatal(resp, err)
	}
	for _, tried := range resp.Tried {
		if tried.Provider != "codex" || tried.Model != "first" || tried.ErrorCode != "invalid_model" || tried.Usage != (codex.Usage{Input: 100, Output: 7, CachedInput: 20}) {
			t.Fatal(tried)
		}
	}
	checkTriedResult(t, ending, resp, err)
}

func checkTriedResult(t *testing.T, ending string, resp codex.Response, err error) {
	switch ending {
	case "success":
		if err != nil || resp.Status != "completed" || len(resp.Items) != 0 {
			t.Fatal(resp, err)
		}
	case "rejected":
		var rejected *codex.ErrProviderRejected
		if !errors.As(err, &rejected) || len(resp.Items) != 0 {
			t.Fatal(resp, err)
		}
	case "exhausted":
		var exhausted *codex.ErrAccountExhausted
		if !errors.As(err, &exhausted) || len(resp.Items) != 0 {
			t.Fatal(resp, err)
		}
	case "last failed":
		if err != nil || resp.Status != "failed" || resp.Usage.Input != 100 {
			t.Fatal(resp, err)
		}
	}
}
