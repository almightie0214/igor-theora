package taskloop_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 64: a Task continues on the next account after a quota limit and stops with the exhaustion reason if all accounts are blocked.
func TestAccountTaskQuotaFallback(t *testing.T) {
	t.Parallel()
	for _, exhausted := range []bool{false, true} {
		name := "next account continues"
		if exhausted {
			name = "all accounts exhausted"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTask(t)
			testdir.Write(t, filepath.Join(f.opts.Profile, ".theora", "secrets", "codex-auth-2.json"), `{"provider":"codex","api_key":"second-fixture"}`)
			f.impl = func(r *http.Request, req codex.Request) (codex.Response, error) {
				var readBase bool
				for _, item := range req.Items {
					if item.Kind == "function_call_output" && strings.Contains(item.Output, "base\n") {
						readBase = true
					}
				}
				if r.Header.Get("Authorization") != "Bearer second-fixture" && !readBase {
					return respond(call("read", "path", "base.txt")), nil
				}
				if exhausted || r.Header.Get("Authorization") != "Bearer second-fixture" {
					return codex.Response{}, &testdir.HTTPError{Status: 429, Body: `{"error":{"type":"usage_limit_reached"}}`}
				}
				if !readBase {
					return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "missing previous read result"}
				}
				return respond(write("document.txt", "Completed by the second account."), done()), nil
			}
			if exhausted {
				err := f.run()
				if err == nil {
					t.Fatal("Task finished after all accounts reached quota")
				}
				if result := f.result(); result.Reason != "all_blocked" {
					t.Fatalf("stopped with %s: %s", result.Reason, result.Detail)
				}
				return
			}
			f.finish()
			if got := f.file("document.txt"); got != "Completed by the second account." {
				t.Fatalf("landed document: %q", got)
			}
		})
	}
}
