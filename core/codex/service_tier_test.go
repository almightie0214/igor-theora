package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServiceTierDefaultNotSent(t *testing.T) {
	for _, test := range []struct {
		provider, tier string
		present        bool
	}{
		{"codex", "priority", true},
		{"codex", "fast", true},
		{"codex", " arbitrary value ", true},
		{"codex", "", false},
		{"codex", "default", false},
		{"xai", "default", false},
		{"xai", "priority", false},
		{"xai", "", false},
	} {
		t.Run(test.provider+"/"+test.tier, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				value, present := body["service_tier"]
				if present != test.present || (present && value != test.tier) {
					t.Errorf("service_tier = %#v (present %t); want %q (present %t)", value, present, test.tier, test.present)
				}
				respondText(t, w)
			}))
			defer server.Close()
			auth := testAuth()
			opts := CodexOptions(auth)
			if test.provider == "xai" {
				auth.Provider = "xai"
				opts = XAIOptions()
			}
			opts.URL = server.URL
			resp, err := NewClient(auth, opts).Complete(context.Background(), Request{Provider: test.provider, Model: "model", ServiceTier: test.tier})
			if err != nil || resp.Status != "completed" {
				t.Fatalf("response = %#v, %v", resp, err)
			}
		})
	}
}
