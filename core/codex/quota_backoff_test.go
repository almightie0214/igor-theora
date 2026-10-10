package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type scriptedReply struct {
	status int
	header http.Header
}

func TestBackoff429HeadersReachQuota(t *testing.T) {
	five77 := quotaHeader("primary", "77", "300")
	cases := []struct {
		name    string
		replies []scriptedReply
		want    map[string]float64
		failed  bool
	}{
		{"429 then bare 200", []scriptedReply{{429, five77}, {200, nil}}, map[string]float64{"5h": 77}, false},
		{"429 then 200 week", []scriptedReply{{429, five77}, {200, quotaHeader("secondary", "20", "10080")}}, map[string]float64{"5h": 77, "1주": 20}, false},
		{"two 429 then bare 200", []scriptedReply{{429, five77}, {429, quotaHeader("secondary", "20", "10080")}, {200, nil}}, map[string]float64{"5h": 77, "1주": 20}, false},
		{"later 429 wins", []scriptedReply{{429, five77}, {429, quotaHeader("primary", "80", "300")}, {200, nil}}, map[string]float64{"5h": 80}, false},
		{"retry limit", []scriptedReply{{429, five77}, {429, quotaHeader("secondary", "20", "10080")}, {429, nil}, {429, nil}, {429, nil}, {429, nil}}, map[string]float64{"5h": 77, "1주": 20}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, calls, err := runScripted(t, tc.replies)
			if tc.failed != (err != nil) || calls != len(tc.replies) {
				t.Fatalf("calls %d err %v", calls, err)
			}
			var reached *ErrQuotaReached
			if tc.failed && (errors.As(err, &reached) || !errors.Is(err, ErrProviderUnavailable)) {
				t.Fatalf("retry limit must stay unavailable: %v", err)
			}
			if result.Quota == nil || len(result.Quota.Windows) != len(tc.want) {
				t.Fatalf("quota %+v", result.Quota)
			}
			for _, w := range result.Quota.Windows {
				if used, ok := tc.want[w.Label]; !ok || used != w.UsedPercent {
					t.Fatalf("window %+v want %v", w, tc.want)
				}
			}
		})
	}
}

func TestQuotaCreditStateHeaders(t *testing.T) {
	hook := CodexOptions(nil).QuotaFromHeaders
	for _, tc := range []struct{ unlimited, has, want string }{
		{"True", "False", "usable"}, {"False", "True", "usable"}, {"False", "False", "none"}, {"", "False", "none"}, {"False", "", ""}, {"", "", ""},
	} {
		h := http.Header{}
		if tc.unlimited != "" {
			h.Set("x-codex-credits-unlimited", tc.unlimited)
		}
		if tc.has != "" {
			h.Set("x-codex-credits-has-credits", tc.has)
		}
		q, ok := hook(h, "")
		if q.CreditState != tc.want || ok != (tc.want != "") {
			t.Fatalf("%+v: %+v %v", tc, q, ok)
		}
	}
}

func runScripted(t *testing.T, replies []scriptedReply) (Response, int, error) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := replies[min(calls, len(replies)-1)]
		calls++
		for key, values := range reply.header {
			w.Header()[key] = values
		}
		if reply.status != 200 {
			w.WriteHeader(reply.status)
			return
		}
		respondText(t, w)
	}))
	defer server.Close()
	opts := CodexOptions(testAuth())
	opts.URL = server.URL
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	result, err := NewClient(testAuth(), opts).Complete(context.Background(), Request{})
	return result, calls, err
}
