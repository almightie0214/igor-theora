package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type queuedProvider struct {
	responses []codex.Response
	requests  []codex.Request
	before    func()
	err       error
}

func (p *queuedProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	req.Items = append([]codex.Item(nil), req.Items...)
	p.requests = append(p.requests, req)
	if p.before != nil {
		p.before()
	}
	if p.err != nil {
		return codex.Response{}, p.err
	}
	if len(p.responses) == 0 {
		return codex.Response{}, errors.New("response queue exhausted")
	}
	r := p.responses[0]
	p.responses = p.responses[1:]
	return r, nil
}

type fixedClock struct {
	at, deadline time.Time
	cancel       context.CancelFunc
}

func (c *fixedClock) Now() time.Time { return c.at }

func (c *fixedClock) WithTimeout(parent context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	c.deadline = c.at.Add(duration)
	c.cancel = cancel
	return ctx, cancel
}

func (c *fixedClock) advance(duration time.Duration) {
	c.at = c.at.Add(duration)
	if c.cancel != nil && !c.at.Before(c.deadline) {
		c.cancel()
	}
}

func call(name, args string) codex.Item {
	return codex.Item{Kind: "function_call", CallID: name, Name: name, Arguments: args}
}

func response(items ...codex.Item) codex.Response {
	return codex.Response{Status: "completed", Items: items}
}

func testSpec(t *testing.T, replies ...codex.Response) (Spec, *queuedProvider) {
	p := &queuedProvider{responses: replies}
	text := strings.Repeat("contract ", 500)
	return Spec{Role: "implementer", RoleContracts: newRoleFiles(t, text), Worktree: t.TempDir(), Instructions: text, Packet: "task", Clock: &fixedClock{}, Provider: p}, p
}

func TestLoopEndsOnSubmitAndIgnoresLaterCalls(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":["go test"]}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || r.Submit.Summary != "done" || len(p.requests) != 1 {
		t.Fatalf("result=%+v error=%v", r, err)
	}
	if len(r.Conversation.Items) != 3 {
		t.Fatalf("conversation=%+v", r.Conversation)
	}
}

func TestLoopEndsOnAskUser(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("ask_user", `{"question":"Which behavior?","context":"ambiguous"}`)))
	r, err := Run(context.Background(), s)
	var failure *RunError
	if !errors.As(err, &failure) || failure.Failure != "needs_input" || r.Kind != "ask_user" || r.Question.Question != "Which behavior?" {
		t.Fatalf("result=%+v error=%v", r, err)
	}
}

func TestSubmitReviewConsistency(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_review", `{"verdict":"changes_requested","findings":[],"summary":"bad","prior":[]}`)), response(call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)))
	s.Role = "reviewer"
	r, err := Run(context.Background(), s)
	if err != nil || r.Review.Verdict != "pass" || !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "blocking") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNoStepCap(t *testing.T) {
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
