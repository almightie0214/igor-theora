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
			testdir.Write(t, filepath.Join(f.opts.Profile, ".theora", "secrets", "openai-auth-2.json"), `{"provider":"openai","api_key":"second-fixture"}`)
			read := call("read", "path", "base.txt")
			quota := func(want string) testdir.Answer {
				return func(r *http.Request, q codex.Request) (codex.Response, error) {
					if r.Header.Get("Authorization") != want || !strings.Contains(testdir.ToolOutput(q, read.CallID), "base\n") {
						t.Error("quota response was not preceded by the read on the expected account")
					}
					return codex.Response{}, &testdir.HTTPError{Status: 429, Body: "{\"error\":{\"type\":\"usage_limit_reached\"}}"}
				}
			}
			second := testdir.Check(respond(write("document.txt", "Completed by the second account."), done()), func(q codex.Request) {
				if !strings.Contains(testdir.ToolOutput(q, read.CallID), "base\n") {
					t.Error("second account lost the read result")
				}
			})
			var fallback testdir.Answer = func(r *http.Request, q codex.Request) (codex.Response, error) {
				if r.Header.Get("Authorization") != "Bearer second-fixture" {
					t.Error("fallback did not use the second account")
				}
				return second(r, q)
			}
			if exhausted {
				fallback = quota("Bearer second-fixture")
			}
			f.impl = testdir.Steps(testdir.Fixed(respond(read)), quota("Bearer sk-fictional-test-account"), fallback)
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
				t.Fatalf("applied document: %q", got)
			}
		})
	}
}
