package claude

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestOptions(t *testing.T) {
	for _, auth := range []*codex.Auth{nil, {UserAgent: "claude-code/2.1.0"}} {
		opts := Options(auth)
		if opts.URL != "https://api.anthropic.com/v1/messages" || opts.Encode == nil || opts.Decode != nil {
			t.Fatalf("unexpected request-only preset: %+v", opts)
		}
		userAgent := ""
		if auth != nil {
			userAgent = auth.UserAgent
		}
		want := map[string]string{
			"anthropic-version": "2023-06-01",
			"anthropic-beta":    "oauth-2025-04-20,claude-code-20250219",
			"User-Agent":        userAgent,
			"x-app":             "cli",
		}
		headers := opts.Headers("run-1")
		if !reflect.DeepEqual(headers, want) {
			t.Fatalf("headers = %v; want %v", headers, want)
		}
		headers["x-app"] = "changed"
		if !reflect.DeepEqual(opts.Headers("run-2"), want) {
			t.Fatal("header calls share mutable state or depend on run ID")
		}
	}
}
