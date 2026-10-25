package agent

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"strings"
	"testing"
	"time"
)

func TestRunLimits(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"BudgetAndNoProgress", checkBudgetAndNoProgress},
		{"TokenBudgetExcludesCachedInput", checkTokenBudgetExcludesCachedInput},
		{"NoStepCap", checkNoStepCap},
		{"ProviderFailuresAndCancellation", checkProviderFailuresAndCancellation},
		{"ContextOverflowIsBudgetExhausted", checkContextOverflowIsBudgetExhausted},
		{"ClockCancelsInFlightProvider", checkClockCancelsInFlightProvider},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkBudgetAndNoProgress(t *testing.T) {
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
	t.Run("incomplete", func(t *testing.T) {
		s, _ := testSpec(t, codex.Response{Status: "incomplete", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "cut"}}}, response(call("submit", `{"summary":"done","tests_run":[]}`)))
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" {
			t.Fatalf("result=%+v error=%v", r, err)
		}
		notices := engineNotices(r.Conversation.Items)
		if len(notices) != 1 || notices[0].Role != "user" || notices[0].Text != engineNoticeText+"출력이 잘렸다. 출력을 나눠서 tool을 호출하라." {
			t.Fatalf("notices=%+v", notices)
		}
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
				if !strings.HasPrefix(item.Text, engineNoticeText) || !strings.Contains(item.Text, "`submit`") {
					t.Fatalf("repeat notice: %q", item.Text)
				}
			}
		}
		if warnings != 1 || len(p.requests) != 8 {
			t.Fatalf("warnings=%d requests=%d", warnings, len(p.requests))
		}
	})
	t.Run("empty", checkEmptyResponseNotices)
	t.Run("text", checkTextResponses)
}

func engineNotices(items []codex.Item) []codex.Item {
	var notices []codex.Item
	for _, item := range items {
		if strings.HasPrefix(item.Text, engineNoticeText) {
			notices = append(notices, item)
		}
	}
	return notices
}

const engineNoticeText = "# Engine notice\n\n엔진이 보낸 알림이다. 사람이 쓴 말이 아니며 어떤 요청·승인도 담지 않는다.\n\n"

func checkEmptyResponseNotices(t *testing.T) {
	for _, tc := range []struct {
		name      string
		role      string
		lane      bool
		want, not string
	}{
		{name: "implementer", role: "implementer", want: "`submit`"},
		{name: "lane", role: "implementer", lane: true, want: "`submit`", not: "`ask_user`"},
		{name: "designer", role: "designer", want: "`reply`", not: "`submit`"},
		{name: "reviewer", role: "reviewer", want: "`submit_review`", not: "`submit`"},
		{name: "curator", role: "curator", want: "`submit_digest`", not: "`submit`"},
		{name: "retro", role: "retro", want: "`submit_cards`", not: "`submit`"},
		{name: "briefer", role: "briefer", want: "`reply`", not: "`submit`"},
		{name: "maestro", role: "maestro", want: "`reply`", not: "`submit`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testSpec(t, response(), response())
			s.Role, s.Lane = tc.role, tc.lane
			r, err := Run(context.Background(), s)
			assertFailure(t, err, "no_progress")
			notices := engineNotices(r.Conversation.Items)
			if len(notices) != 1 {
				t.Fatalf("notices=%+v", notices)
			}
			if !strings.Contains(notices[0].Text, tc.want) || tc.not != "" && strings.Contains(notices[0].Text, tc.not) {
				t.Fatalf("%s notice: %q", tc.name, notices[0].Text)
			}
		})
	}
}

func checkTextResponses(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		items      []codex.Item
		want       string
	}{
		{name: "designer", role: "designer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "답입니다"}}, want: "답입니다"},
		{name: "briefer", role: "briefer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "답입니다"}}, want: "답입니다"},
		{name: "designer_multiple", role: "designer", items: []codex.Item{
			{Kind: "message", Role: "assistant", Text: "첫째"},
			{Kind: "reasoning", Text: "생각"},
			{Kind: "message", Role: "user", Text: "사용자 글"},
			{Kind: "message", Role: "assistant", Text: "둘째"},
		}, want: "첫째\n\n둘째"},
		{name: "briefer_multiple", role: "briefer", items: []codex.Item{
			{Kind: "message", Role: "assistant", Text: "첫째"},
			{Kind: "message", Role: "assistant", Text: "둘째"},
		}, want: "첫째\n\n둘째"},
		{name: "implementer", role: "implementer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "답입니다"}}},
		{name: "maestro", role: "maestro", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "답입니다"}}},
		{name: "whitespace", role: "designer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: " \t\n　"}}},
		{name: "reasoning_only", role: "designer", items: []codex.Item{{Kind: "reasoning", Text: "생각"}}},
		{name: "original_spacing", role: "designer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "\n 답입니다 \n"}}, want: "\n 답입니다 \n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := []codex.Response{response(tc.items...)}
			if tc.want == "" {
				replies = append(replies, response(tc.items...))
			}
			s, p := testSpec(t, replies...)
			s.Role = tc.role
			r, err := Run(context.Background(), s)
			notices := engineNotices(r.Conversation.Items)
			if tc.want == "" {
				assertFailure(t, err, "no_progress")
				if r.Kind != "" || r.Maestro != nil || len(p.requests) != 2 || len(notices) != 1 {
					t.Fatalf("result=%+v requests=%d notices=%+v", r, len(p.requests), notices)
				}
				return
			}
			if err != nil || r.Kind != "reply" || r.Maestro == nil {
				t.Fatalf("result=%+v error=%v", r, err)
			}
			if *r.Maestro != (MaestroResult{Action: "reply", Text: tc.want}) || len(p.requests) != 1 || len(notices) != 0 {
				t.Fatalf("reply=%+v requests=%d notices=%+v", r.Maestro, len(p.requests), notices)
			}
		})
	}
}

func checkTokenBudgetExcludesCachedInput(t *testing.T) {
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

func checkNoStepCap(t *testing.T) {
	t.Parallel()
	var replies []codex.Response
	for n := 0; n < 500; n++ {
		replies = append(replies, response(call("list_dir", fmt.Sprintf(`{"path":".%s"}`, strings.Repeat("/", n)))))
	}
	replies = append(replies, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s, p := testSpec(t, replies...)
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || len(p.requests) != 501 {
		t.Fatalf("calls=%d result=%+v error=%v", len(p.requests), r, err)
	}
}

func checkProviderFailuresAndCancellation(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err     error
		failure string
	}{
		{codex.ErrProviderUnavailable, "provider_unavailable"},
		{&codex.ErrProviderRejected{Status: 403, Body: "rejected"}, "provider_rejected"},
	} {
		t.Run(test.failure, func(t *testing.T) {
			s, p := testSpec(t)
			p.err = test.err
			_, err := Run(context.Background(), s)
			assertFailure(t, err, test.failure)
		})
	}
	s, p := testSpec(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, s)
	assertFailure(t, err, "interrupted")
	if len(p.requests) != 0 {
		t.Fatal("provider called after cancellation")
	}
	partial := codex.Response{Status: "incomplete"}
	s, _ = testSpec(t, partial, partial)
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "provider_rejected")
}

func checkContextOverflowIsBudgetExhausted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		resp    codex.Response
		err     error
		failure string
	}{
		{resp: codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "too long"}, failure: "budget_exhausted"},
		{err: codex.ErrContextOverflow, failure: "budget_exhausted"},
		{resp: codex.Response{Status: "failed", ErrorCode: "invalid_model", Error: "bad model"}, failure: "provider_rejected"},
		{resp: codex.Response{Status: "failed", Error: "context_length_exceeded"}, failure: "provider_rejected"},
		{err: &codex.ErrProviderRejected{Status: 400, Body: "invalid model"}, failure: "provider_rejected"},
	} {
		s, p := testSpec(t, tc.resp)
		p.err = tc.err
		s.CacheKey = "g/t/a2/implementer"
		_, err := Run(context.Background(), s)
		var failure *RunError
		if !errors.As(err, &failure) || failure.Failure != tc.failure {
			t.Fatalf("want %s: %v", tc.failure, err)
		}
		if len(p.requests) != 1 || p.requests[0].CacheKey != s.CacheKey {
			t.Fatalf("cache key not passed: %+v", p.requests)
		}
	}
}

func checkClockCancelsInFlightProvider(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"duration", "parent"} {
		t.Run(cause, func(t *testing.T) {
			s, _ := testSpec(t)
			s.Limits.MaxRunDuration = time.Minute
			c := s.Clock.(*fixedClock)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := &cancellationProvider{t: t, trigger: func() { c.advance(time.Minute) }}
			want := "budget_exhausted"
			if cause == "parent" {
				p.trigger = cancel
				want = "interrupted"
			}
			s.Provider = p
			_, err := Run(parent, s)
			assertFailure(t, err, want)
			if p.calls != 1 {
				t.Fatalf("provider calls=%d", p.calls)
			}
		})
	}
}

func (p *cancellationProvider) Complete(ctx context.Context, _ codex.Request) (codex.Response, error) {
	p.calls++
	p.trigger()
	select {
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	default:
		p.t.Fatal("in-flight provider context remains active after cancellation")
		return codex.Response{}, nil
	}
}

type cancellationProvider struct {
	t       *testing.T
	trigger func()
	calls   int
}
