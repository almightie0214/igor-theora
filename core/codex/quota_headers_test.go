package codex

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func codexHeaders() http.Header {
	h := make(http.Header)
	for k, v := range map[string]string{
		"x-codex-primary-used-percent": "1", "x-codex-primary-window-minutes": "10080", "x-codex-primary-reset-at": "1791374400",
		"x-codex-secondary-used-percent": "0", "x-codex-secondary-window-minutes": "0", "x-codex-secondary-reset-at": "",
		"x-codex-plan-type": "pro", "x-codex-credits-balance": "123.4500", "x-codex-credits-has-credits": "True", "x-codex-credits-unlimited": "False",
	} {
		h.Set(k, v)
	}
	return h
}

func TestCodexQuotaFromHeaders(t *testing.T) {
	hook := CodexOptions(nil).QuotaFromHeaders
	q, ok := hook(codexHeaders(), "")
	if !ok || len(q.Windows) != 1 || q.Plan != "pro" || q.Credits != "123.4500" || q.CreditState != "usable" {
		t.Fatal(q, ok)
	}
	w := q.Windows[0]
	if w.Label != "1주" || w.UsedPercent != 1 || w.ResetsAt.Unix() != 1791374400 {
		t.Fatal(w)
	}
	if _, ok := hook(http.Header{}, ""); ok {
		t.Fatal("empty header changed quota")
	}
	for _, bad := range []string{"NaN", "Inf", "-1", "101", "bad"} {
		h := codexHeaders()
		h.Set("x-codex-primary-used-percent", bad)
		if q, _ := hook(h, ""); len(q.Windows) != 0 {
			t.Fatalf("accepted %s", bad)
		}
	}
	h := codexHeaders()
	h.Set("x-codex-credits-unlimited", "True")
	h.Set("x-codex-primary-reset-at", "bad")
	q, _ = hook(h, "")
	if q.Credits != "" || !q.Windows[0].ResetsAt.IsZero() {
		t.Fatal(q)
	}
}

func TestXAIQuotaFromHeaders(t *testing.T) {
	h := make(http.Header)
	h.Set("x-ratelimit-limit-requests", "8300")
	h.Set("x-ratelimit-remaining-requests", "4150")
	h.Set("x-ratelimit-limit-tokens", "53000000")
	h.Set("x-ratelimit-remaining-tokens", "53000000")
	hook := XAIOptions().QuotaFromHeaders
	q, ok := hook(h, "")
	if !ok || len(q.Windows) != 2 || q.Windows[0].Label != "요청" || q.Windows[0].UsedPercent != 50 || q.Windows[1].Label != "토큰" || q.Windows[1].UsedPercent != 0 || !q.Windows[0].ResetsAt.IsZero() {
		t.Fatal(q)
	}
	h.Del("x-ratelimit-remaining-requests")
	q, ok = hook(h, "")
	if !ok || len(q.Windows) != 1 || q.Windows[0].Label != "토큰" {
		t.Fatal(q)
	}
	h.Set("x-ratelimit-limit-tokens", "0")
	if _, ok := hook(h, ""); ok {
		t.Fatal("zero limit accepted")
	}
}

func TestCompleteAttachesQuotaOnSuccessOnly(t *testing.T) {
	for _, status := range []int{200, 201, 400} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for k, values := range codexHeaders() {
				w.Header()[k] = values
			}
			w.WriteHeader(status)
		}))
		opts := CodexOptions(nil)
		opts.URL = srv.URL
		opts.Decode = func(io.Reader, StreamObserver) (Response, error) { return Response{Status: "completed"}, nil }
		q, err := NewClient(quotaAuth(t, "codex"), opts).Complete(context.Background(), Request{})
		srv.Close()
		if (q.Quota != nil) != (status < 300) || (err == nil) != (status < 300) {
			t.Fatalf("status=%d %+v %v", status, q, err)
		}
	}
}
