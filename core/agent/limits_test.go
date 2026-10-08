package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestPriorAppendsRoundMessageToPriorItems(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	old := []codex.Item{{Kind: "message", Role: "user", Text: "original task"}, call("list_dir", `{"path":"."}`), {Kind: "function_call_output", CallID: "list_dir", Output: "old output"}}
	s.Prior = &Conversation{Items: old}
	s.RoundMessage = "# Round 2\ngate failed"
	_, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	got := p.requests[0].Items
	if len(got) != len(old)+1 || !reflect.DeepEqual(got[:len(old)], old) || got[len(old)].Text != s.RoundMessage || got[len(old)].Role != "user" {
		t.Fatalf("request=%+v", got)
	}
	if len(old) != 3 || old[2].Output != "old output" {
		t.Fatal("prior mutated")
	}
}

func TestSubmitInFixRoundRequiresAllDispositions(t *testing.T) {
	t.Parallel()
	invalid := []string{
		`{"summary":"done","tests_run":[]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test"}]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test"},{"finding":1,"action":"fixed","reason":"test"}]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test"},{"finding":2,"action":"rejected","reason":""}]}`,
	}
	for i, args := range invalid {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", args)), response(call("submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test passes"},{"finding":2,"action":"rejected","reason":"requirement contradicts claim"}]}`)))
			s.RoundMessage = BuildRoundMessage(2, "", []Finding{{Summary: "one"}, {Summary: "two"}})
			r, err := Run(context.Background(), s)
			if err != nil || len(p.requests) != 2 || len(r.Submit.Dispositions) != 2 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			if !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "rejected") {
				t.Fatal("missing rejection result")
			}
		})
	}
}

func TestSubmitWithoutFindingsAcceptsEmptyDispositions(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[],"dispositions":[]}`)))
	s.RoundMessage = BuildRoundMessage(2, "gate passed", nil)
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || len(p.requests) != 1 || len(r.Submit.Dispositions) != 0 {
		t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
	}
}

func TestPathEscapeIsDenied(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t)
	outside := t.TempDir()
	toolDirectoryLink(t, outside, filepath.Join(s.Worktree, "outside"))
	paths := []string{"../escape", filepath.Join(outside, "x"), "outside/x", ".git/config", ".theora/x"}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			args, err := json.Marshal(map[string]string{"path": path, "content": "bad"})
			if err != nil {
				t.Fatal(err)
			}
			p := &queuedProvider{responses: []codex.Response{response(call("write_file", string(args))), response(call("submit", `{"summary":"done","tests_run":[]}`))}}
			s.Provider = p
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit" || !strings.Contains(p.requests[1].Items[2].Output, "tool_denied") {
				t.Fatalf("%+v %v", r, err)
			}
		})
	}
	p := &queuedProvider{}
	for i := 0; i < 10; i++ {
		p.responses = append(p.responses, response(call("write_file", fmt.Sprintf(`{"path":"../%d","content":"bad"}`, i))))
	}
	s.Provider = p
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "tool_denied")
	if len(p.requests) != 10 {
		t.Fatalf("requests=%d", len(p.requests))
	}
	if _, err := os.Stat(filepath.Join(outside, "x")); !os.IsNotExist(err) {
		t.Fatal("outside file was modified")
	}
}

func TestInputElisionOldestToolOutputFirst(t *testing.T) {
	t.Parallel()
	items := []codex.Item{{Kind: "message", Role: "user", Text: "keep original"}, call("read_file", `{"path":"a"}`), {Kind: "function_call_output", CallID: "read_file", Output: strings.Repeat("a", 1000)}, call("search", `{"pattern":"b"}`), {Kind: "function_call_output", CallID: "search", Output: strings.Repeat("b", 1000)}}
	got, err := elideInput(items, 1300)
	if err != nil {
		t.Fatal(err)
	}
	if got[2].Output != `[elided: 1000 bytes of read_file output; {"path":"a"}; read_output "read_file"]` || got[4].Output != items[4].Output || !reflect.DeepEqual(got[0], items[0]) || len(items[2].Output) != 1000 {
		t.Fatalf("items=%+v", got)
	}
	_, err = elideInput(items, 5)
	assertFailure(t, err, "budget_exhausted")
}

func TestBudgetAndNoProgress(t *testing.T) {
	t.Parallel()
	t.Run("tokens", func(t *testing.T) {
		r := response(call("submit", `{"summary":"done","tests_run":[]}`))
		r.Usage = codex.Usage{Input: 6, Output: 5}
		s, _ := testSpec(t, r)
		s.Limits.MaxTotalTokens = 10
		result, err := Run(context.Background(), s)
		assertFailure(t, err, "budget_exhausted")
		if result.Usage.Input != 6 || result.Kind != "" {
			t.Fatalf("%+v", result)
		}
	})
	t.Run("wall", func(t *testing.T) {
		s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
		c := s.Clock.(*fixedClock)
		s.Limits.MaxRunDuration = time.Minute
		p.before = func() { c.at = c.at.Add(2 * time.Minute) }
		_, err := Run(context.Background(), s)
		assertFailure(t, err, "budget_exhausted")
	})
	t.Run("identical", func(t *testing.T) {
		s, p := testSpec(t)
		for i := 0; i < 8; i++ {
			p.responses = append(p.responses, response(call("list_dir", `{"path":"."}`)))
		}
		r, err := Run(context.Background(), s)
		assertFailure(t, err, "no_progress")
		warnings := 0
		for _, item := range r.Conversation.Items {
			if strings.Contains(item.Text, "같은 호출을 반복") {
				warnings++
			}
		}
		if warnings != 1 || len(p.requests) != 8 {
			t.Fatalf("warnings=%d requests=%d", warnings, len(p.requests))
		}
	})
	t.Run("empty", func(t *testing.T) {
		s, _ := testSpec(t, response(), response())
		_, err := Run(context.Background(), s)
		assertFailure(t, err, "no_progress")
	})
}

func TestTokenBudgetExcludesCachedInput(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		limit   int
		replies int
		budget  bool
	}{
		{name: "below limit", limit: 500, replies: 4},
		{name: "exceeds limit", limit: 500, replies: 5, budget: true},
		{name: "exact limit", limit: 550, replies: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t)
			s.Limits.MaxTotalTokens = tc.limit
			for i := 0; i < tc.replies; i++ {
				item := call("list_dir", fmt.Sprintf(`{"path":".%s"}`, strings.Repeat("/", i)))
				if i == tc.replies-1 {
					item = call("submit", `{"summary":"done","tests_run":[]}`)
				}
				r := response(item)
				r.Usage = codex.Usage{Input: 900, CachedInput: 800, Output: 10}
				p.responses = append(p.responses, r)
			}
			result, err := Run(context.Background(), s)
			if tc.budget {
				assertFailure(t, err, "budget_exhausted")
				if result.Kind != "" {
					t.Fatalf("over-budget submit executed: %s", result.Kind)
				}
			} else if err != nil || result.Kind != "submit" {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			if len(p.requests) != tc.replies {
				t.Fatalf("requests=%d want=%d", len(p.requests), tc.replies)
			}
			want := codex.Usage{Input: 900 * tc.replies, CachedInput: 800 * tc.replies, Output: 10 * tc.replies}
			if result.Usage != want {
				t.Fatalf("usage=%+v want=%+v", result.Usage, want)
			}
		})
	}
}

func TestDefaultTokenBudget(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t)
	got, err := prepareSpec(s)
	if err != nil || got.Limits.MaxTotalTokens != 1000000 {
		t.Fatalf("default token limit=%d error=%v", got.Limits.MaxTotalTokens, err)
	}
}

func assertFailure(t *testing.T, err error, want string) {
	var failure *RunError
	if !errors.As(err, &failure) || failure.Failure != want {
		t.Fatalf("error=%v want=%s", err, want)
	}
}
