package codex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestModelWindowsReadsBothFields(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       map[string]int
	}{
		{"fields", `{"data":[{"id":"claude-test","max_input_tokens":1000000,"context_length":99},{"id":"grok-test","context_length":500000},{"id":"unknown"},{"id":"zero","max_input_tokens":0,"context_length":99},{"id":"","context_length":123}]}`, map[string]int{"claude-test": 1000000, "grok-test": 500000, "unknown": 0, "zero": 0}},
		{"empty", `{"data":[]}`, map[string]int{}},
		{"broken", `{"data":[`, nil},
		{"missing-data", `{}`, nil},
		{"wrong-window", `{"data":[{"id":"bad","max_input_tokens":"many"}]}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-access" {
					t.Error("bad list request", r.Method, r.Header)
				}
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			windows, err := NewClient(quotaAuth(t, "xai"), Options{ModelsURL: server.URL}).ModelWindows(context.Background())
			if (err != nil) != (tc.want == nil) || !reflect.DeepEqual(windows, tc.want) {
				t.Fatal(windows, err)
			}
		})
	}
}
