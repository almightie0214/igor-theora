package agent

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunLimits(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"UsageAndNoProgress", checkUsageAndNoProgress},
		{"UnboundedUsage", checkUnboundedUsage},
		{"NoStepCap", checkNoStepCap},
		{"ProviderFailuresAndCancellation", checkProviderFailuresAndCancellation},
		{"ContextOverflow", checkContextOverflow},
		{"ParentCancelsInFlightProvider", checkParentCancelsInFlightProvider},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkUsageAndNoProgress(t *testing.T) {
	t.Parallel()
	t.Run("tokens", func(t *testing.T) {
		r := response(call("submit", `{"summary":"done","tests_run":[]}`))
		r.Usage = codex.Usage{Input: 1000001, Output: 5}
		s, _ := testSpec(t, r)
		result, err := Run(context.Background(), s)
		if err != nil || result.Usage != r.Usage || result.Kind != "submit" {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
	t.Run("wall", func(t *testing.T) {
		s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
		c := s.Clock.(*fixedClock)
		p.before = func() { c.advance(3 * time.Hour) }
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" {
			t.Fatalf("result=%+v err=%v", r, err)
		}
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
		name        string
		role, stage string
		lane        bool
		want, not   string
	}{
		{name: "implementer", role: "implementer", want: "`submit`"},
		{name: "lane", role: "implementer", lane: true, want: "`submit`"},
		{name: "designer", role: "designer", want: "`reply`", not: "`submit`"},
		{name: "reviewer", role: "reviewer", want: "`submit_review`", not: "`submit`"},
		{name: "curate", role: "retro", stage: "curate", want: "`submit_digest`", not: "`submit`"},
		{name: "retro", role: "retro", want: "`submit_cards`", not: "`submit`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testSpec(t, response(), response())
			s.Role, s.Stage, s.Lane = tc.role, tc.stage, tc.lane
			r, err := Run(context.Background(), s)
			assertFailure(t, err, "no_progress")
			notices := engineNotices(r.Conversation.Items)
			if len(notices) != 1 {
				t.Fatalf("notices=%+v", notices)
			}
			if !strings.Contains(notices[0].Text, tc.want) || tc.not != "" && strings.Contains(notices[0].Text, tc.not) {
				t.Fatalf("%s notice: %q", tc.name, notices[0].Text)
			}
			if strings.Contains(notices[0].Text, `{"calls":`) {
				t.Fatalf("HTTP response got a CLI format hint: %q", notices[0].Text)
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
		{name: "designer_multiple", role: "designer", items: []codex.Item{
			{Kind: "message", Role: "assistant", Text: "첫째"},
			{Kind: "reasoning", Text: "생각"},
			{Kind: "message", Role: "user", Text: "사용자 글"},
			{Kind: "message", Role: "assistant", Text: "둘째"},
		}, want: "첫째\n\n둘째"},
		{name: "implementer", role: "implementer", items: []codex.Item{{Kind: "message", Role: "assistant", Text: "답입니다"}}},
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
				if r.Kind != "" || r.Reply != nil || len(p.requests) != 2 || len(notices) != 1 {
					t.Fatalf("result=%+v requests=%d notices=%+v", r, len(p.requests), notices)
				}
				return
			}
			if err != nil || r.Kind != "reply" || r.Reply == nil {
				t.Fatalf("result=%+v error=%v", r, err)
			}
			if !reflect.DeepEqual(*r.Reply, ReplyResult{Action: "reply", Text: tc.want}) || len(p.requests) != 1 || len(notices) != 0 {
				t.Fatalf("reply=%+v requests=%d notices=%+v", r.Reply, len(p.requests), notices)
			}
		})
	}
}

func checkUnboundedUsage(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t)
	for i := 0; i < 5; i++ {
		item := call("list_dir", fmt.Sprintf(`{"path":".%s"}`, strings.Repeat("/", i)))
		if i == 4 {
			item = call("submit", `{"summary":"done","tests_run":[]}`)
		}
		r := response(item)
		r.Usage = codex.Usage{Input: 900000, CachedInput: 800000, Output: 10}
		p.responses = append(p.responses, r)
	}
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "submit" {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	if len(p.requests) != 5 {
		t.Fatalf("requests=%d want=5", len(p.requests))
	}
	want := codex.Usage{Input: 4500000, CachedInput: 4000000, Output: 50}
	if result.Usage != want {
		t.Fatalf("usage=%+v want=%+v", result.Usage, want)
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
	s, p = testSpec(t, partial, partial)
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if len(p.requests) != 2 || !strings.Contains(err.Error(), "repeated incomplete response") {
		t.Fatalf("requests=%d error=%v", len(p.requests), err)
	}
}

func providerFailureCases() []struct {
	name, failure string
	resp          codex.Response
	cause         error
} {
	cases := []struct {
		name, failure string
		resp          codex.Response
		cause         error
	}{
		{name: "provider error", failure: "internal_error", cause: errors.New("provider down")},
		{name: "context error", failure: "context_overflow", cause: codex.ErrContextOverflow},
		{name: "quota error", failure: "provider_unavailable", cause: &codex.ErrQuotaReached{Body: "usage limit reached"}},
		{name: "credit error", failure: "provider_unavailable", cause: &codex.ErrCreditExhausted{Status: 429, Body: "no credits remaining"}},
		{name: "credential error", failure: "provider_rejected", cause: &codex.ErrProviderRejected{Status: 401, Body: "invalid key"}},
		{name: "request error", failure: "internal_error", cause: &codex.ErrRequestRejected{Status: 400, Body: "invalid model"}},
		{name: "unknown status", failure: "internal_error", resp: codex.Response{Status: "unexpected"}},
		{name: "message is not code", failure: "internal_error", resp: codex.Response{Status: "failed", Error: "context_length_exceeded"}},
	}
	for _, tc := range []struct{ code, failure string }{
		{"usage_limit_reached", "provider_unavailable"},
		{"rate_limit_exceeded", "provider_unavailable"},
		{"insufficient_quota", "provider_unavailable"},
		{"credit_balance_exhausted", "provider_unavailable"},
		{"organization_spend_limit_exceeded", "provider_unavailable"},
		{"project_spend_limit_exceeded", "provider_unavailable"},
		{"organization_usage_limit_exceeded", "provider_unavailable"},
		{"insufficient_credits", "provider_unavailable"},
		{"enforced_spend_limit_reached", "provider_unavailable"},
		{"usage_not_included", "provider_rejected"},
		{"context_length_exceeded", "context_overflow"},
		{"invalid_model", "internal_error"},
		{"refusal", "internal_error"},
		{"content_policy", "internal_error"},
		{"", "internal_error"},
	} {
		cases = append(cases, struct {
			name, failure string
			resp          codex.Response
			cause         error
		}{name: "failed " + tc.code, failure: tc.failure, resp: codex.Response{Status: "failed", ErrorCode: tc.code, Error: "provider failure details"}})
	}
	return cases
}

func checkContextOverflow(t *testing.T) {
	t.Parallel()
	for _, tc := range providerFailureCases() {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, tc.resp)
			p.err = tc.cause
			s.CacheKey = "g/t/a2/implementer"
			_, err := Run(t.Context(), s)
			assertFailure(t, err, tc.failure)
			if tc.cause != nil && !errors.Is(err, tc.cause) || tc.resp.Error != "" && !strings.Contains(err.Error(), tc.resp.Error) {
				t.Fatalf("failure lost provider details: %v", err)
			}
			if len(p.requests) != 1 || p.requests[0].CacheKey != s.CacheKey {
				t.Fatalf("cache key not passed: %+v", p.requests)
			}
		})
	}
}

func checkParentCancelsInFlightProvider(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"cancel", "deadline"} {
		t.Run(cause, func(t *testing.T) {
			s, _ := testSpec(t)
			c := s.Clock.(*fixedClock)
			parent, cancel := c.WithTimeout(loopContext(t), 4*time.Hour)
			defer cancel()
			p := &cancellationProvider{t: t, trigger: func() {
				c.advance(3 * time.Hour)
				if parent.Err() != nil {
					t.Error("parent ended before its deadline")
				}
				if cause == "deadline" {
					c.advance(time.Hour)
				} else {
					cancel()
				}
			}}
			s.Provider = p
			_, err := Run(parent, s)
			assertFailure(t, err, "interrupted")
			if p.calls != 1 || !errors.Is(err, parent.Err()) {
				t.Fatalf("provider calls=%d err=%v parent=%v", p.calls, err, parent.Err())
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
		err := errors.New("in-flight provider context remains active after cancellation")
		p.t.Error(err)
		return codex.Response{}, err
	}
}

type cancellationProvider struct {
	t       *testing.T
	trigger func()
	calls   int
}
