package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ERestartContinuesReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blocked := make(chan struct{})
	requests := make(chan codex.Request, 3)
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return rejectReview(), nil
		case 1:
			requests <- req
			f.clock.advance(time.Minute)
			return response(toolCall("read_file", map[string]any{"path": "t1.txt"})), nil
		case 2:
			requests <- req
			close(blocked)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		default:
			requests <- req
			return passReview(1), nil
		}
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		if strings.Contains(req.Items[len(req.Items)-1].Text, "같은 diff의 리뷰") {
			t.Error("review conversation leaked into implementer")
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, blocked)
	f.cancel()
	checkStopped(t, stopped)
	first := runsAt(f.runs("t1"), "review")[1]
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	next := resetReview(t, f)
	spec := f.e.agentSpec(f.ctx, next, "reviewer")
	if !spec.Continued || spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens-6 || spec.Limits.MaxRunDuration != f.deps.Limits.MaxRunDuration-time.Minute {
		t.Fatalf("review spec: %+v", spec)
	}
	f.done()
	initial, last, continued := <-requests, <-requests, <-requests
	checkReviewRequest(t, last, continued, reviewRestartMessage)
	if len(last.Items) != len(initial.Items)+2 || last.Items[1].Kind != "function_call" || last.Items[2].Kind != "function_call_output" || !strings.Contains(last.Items[2].Output, "first") {
		t.Fatalf("response and tool result missing: %+v", last.Items)
	}
	checkReviewRuns(t, f, first)
}

func checkReviewRuns(t *testing.T, f *fixture, first store.Run) {
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || reviews[2].Attempt != 1 || reviews[2].Round != 2 || continuedID(reviews[2]) != first.ID || f.provider.count("t1/implementer") != 2 {
		t.Fatalf("continued review runs: %+v", reviews)
	}
	events, err := f.db.Events(f.ctx, reviews[2].ID)
	if err != nil || continuedNote(events) != first.ID || events[0].Kind != "note" {
		t.Fatalf("review provenance note: %+v %v", events, err)
	}
}

func checkReviewRequest(t *testing.T, last, continued codex.Request, restart string) {
	if len(continued.Items) != len(last.Items)+1 {
		t.Fatalf("continued items: %+v", continued.Items)
	}
	before, _ := json.Marshal(last.Items)
	after, _ := json.Marshal(continued.Items[:len(last.Items)])
	if !bytes.Equal(before, after) || continued.Items[len(last.Items)].Text != restart {
		t.Fatalf("review prefix or restart changed: %+v", continued.Items)
	}
	if last.Instructions != continued.Instructions || !reflect.DeepEqual(last.Tools, continued.Tools) || continued.CacheKey != "g1/t1/a1/reviewer" || last.CacheKey != continued.CacheKey {
		t.Fatal("review request instructions/tools/cache changed")
	}
}

func TestProviderFailureContinuesReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	requests := make(chan codex.Request, 2)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(toolCall("read_file", map[string]any{"path": "t1.txt"})), nil
		case 1:
			requests <- req
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			requests <- req
			return passReview(), nil
		}
	})
	f.until(func() bool { return f.task("t1").Status == graph.ReadyStatus && f.provider.count("t1/reviewer") == 2 })
	first := runsAt(f.runs("t1"), "review")[0]
	f.clock.advance(time.Minute)
	f.done()
	checkReviewRequest(t, <-requests, <-requests, restartText(graph.ProviderUnavailable, "reviewer"))
	last := runsAt(f.runs("t1"), "review")[1]
	if last.Attempt != 1 || last.Round != 1 || continuedID(last) != first.ID || f.provider.count("t1/implementer") != 1 {
		t.Fatalf("provider-failed review restarted wrong stages: %+v", last)
	}
}

// Leave an open review with a real prepare, submitted implement, capture and gate.
func seedReviewAttempt(t *testing.T, f *fixture, packetChange func(string) string) *attemptState {
	a := seedSubmittedAttempt(t, f)
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.candidate, false) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "review"); err != nil {
		t.Fatal(err)
	}
	a.packet.CandidateCommit = a.candidate
	packet := f.e.agentSpec(f.ctx, a, "reviewer").Packet
	if packetChange != nil {
		packet = packetChange(packet)
	}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: packet}}}, f.clock.Now())
	return a
}

func resetReview(t *testing.T, f *fixture) *attemptState {
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.entry != "review" || f.task("t1").Status != graph.Running || f.task("t1").Attempt != 1 {
		t.Fatalf("review reset instead of restarted: %+v %s", next, f.log.String())
	}
	return next
}

func TestRestartReviewStartsNewRoundFresh(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := seedReviewAttempt(t, f, nil)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Reviewing"}), f.clock.Now())
	resetReview(t, f)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		if len(req.Items) != 1 || strings.Contains(req.Items[0].Text, "# Restart") {
			t.Errorf("new round continued old review: %+v", req.Items)
		}
		return passReview(1), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		last := req.Items[len(req.Items)-1].Text
		if strings.Contains(last, "같은 diff의 리뷰") || !strings.HasPrefix(last, "# Round 2") {
			t.Errorf("review overwrote implement conversation: %+v", req.Items)
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	f.done()
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || reviews[2].Round != 2 || continuedID(reviews[2]) != 0 || f.provider.count("t1/implementer") != 1 {
		t.Fatalf("new round review runs: %+v", reviews)
	}
}

func TestRestartReviewWithInterruptedVerdictStartsFresh(t *testing.T) {
	t.Parallel()
	for _, verdict := range []string{"pass", "changes_requested"} {
		t.Run(verdict, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := seedReviewAttempt(t, f, nil)
			a.findings = []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "Old finding", Reason: "Old obligation"}}
			a.submit.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Corrected"}}
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				packet := req.Items[0].Text
				if n == 0 {
					requireText(t, packet, "Old finding", "Old obligation")
					if verdict == "pass" {
						return passReview(1), nil
					}
					return response(toolCall("submit_review", map[string]any{"verdict": verdict, "summary": "New finding", "prior": []map[string]any{{"finding": 1, "resolved": true, "reason": "Fixed"}}, "findings": []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "New finding", Reason: "New obligation"}}})), nil
				}
				if len(req.Items) != 1 || strings.Contains(packet, "Old finding") || strings.Contains(packet, "# Restart") {
					t.Errorf("completed interrupted verdict reused old packet: %+v", req.Items)
				}
				if verdict == "changes_requested" {
					requireText(t, packet, "# Prior findings", "New finding", "New obligation")
					return passReview(1), nil
				}
				if strings.Contains(packet, "# Prior findings") {
					t.Error("completed pass retained old validation obligations", packet)
				}
				return passReview(), nil
			})
			value := saveInterruptedReviewVerdict(t, f, a, verdict)
			next := resetReview(t, f)
			spec := f.e.agentSpec(f.ctx, next, "reviewer")
			if next.reviewPrior != nil || spec.Prior != nil || spec.Continued || spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens {
				t.Fatal("completed interrupted verdict continued conversation or budget")
			}
			if !reflect.DeepEqual(next.findings, value.Findings) {
				t.Fatalf("verdict findings lost: %+v want %+v", next.findings, value.Findings)
			}
			f.done()
			reviews := runsAt(f.runs("t1"), "review")
			if len(reviews) != 2 || continuedID(reviews[1]) != 0 || reviews[1].Status != "succeeded" || reviews[1].Attempt != 1 || reviews[1].Round != 1 || f.provider.count("t1/implementer") != 0 {
				t.Fatalf("completed interrupted review lifecycle: %+v", reviews)
			}
		})
	}
}

func saveInterruptedReviewVerdict(t *testing.T, f *fixture, a *attemptState, verdict string) agent.Review {
	// Cancel after the accepted terminal tool, before closing the review.
	err := f.e.review(f.ctx, a)
	if err != nil && failure(err) != graph.ReviewRejected {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	out := f.e.fail(ctx, a, context.Canceled)
	first := runsAt(f.runs("t1"), "review")[0]
	var value agent.Review
	if out.err != nil || out.event.Failure != graph.Interrupted || first.Status != "interrupted" || json.Unmarshal([]byte(first.Result), &value) != nil || value.Verdict != verdict {
		t.Fatalf("interrupted verdict not saved: %+v %+v", out, first)
	}
	return value
}

func TestRestartReviewWithoutResponseStartsFresh(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	seedReviewAttempt(t, f, nil)
	next := resetReview(t, f)
	if next.reviewPrior != nil || f.e.agentSpec(f.ctx, next, "reviewer").Continued {
		t.Fatal("review without response continued")
	}
	checkFreshReview(t, f, next)
}

func TestRestartReviewDiffMismatchStartsFresh(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"diff", "event", "role"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := seedReviewAttempt(t, f, func(packet string) string {
				if mode == "diff" {
					return strings.Replace(packet, "\nDiff: ", "\nDiff: different-", 1)
				}
				return packet
			})
			if mode == "role" {
				appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "assistant", Text: fmt.Sprintf("\nDiff: %s..%s\n", a.base, a.candidate)}}}, f.clock.Now())
			}
			appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "Reviewing"}), f.clock.Now())
			if mode == "event" {
				if err := f.db.AppendEvent(f.ctx, a.runID, agent.ModelRequest, `{"Items":"bad"}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			before := len(f.log.String())
			next := resetReview(t, f)
			logs := f.log.String()[before:]
			if next.reviewPrior != nil || strings.Count(logs, `"level":"WARN"`) != 1 || !strings.Contains(logs, `"task":"g1/t1"`) || !strings.Contains(logs, fmt.Sprintf(`"run":%d`, a.runID)) || !strings.Contains(logs, `"attempt":1`) {
				t.Fatalf("fresh review warning: %s", logs)
			}
			checkFreshReview(t, f, next)
		})
	}
}

func checkFreshReview(t *testing.T, f *fixture, next *attemptState) {
	requests := make(chan codex.Request, 1)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return passReview(), nil
	})
	f.done()
	req := <-requests
	if len(req.Items) != 1 || strings.Contains(req.Items[0].Text, "# Restart") || !strings.Contains(req.Items[0].Text, fmt.Sprintf("\nDiff: %s..%s\n", next.base, next.candidate)) {
		t.Fatalf("fresh packet: %+v", req.Items)
	}
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 2 || continuedID(reviews[1]) != 0 || len(runsAt(f.runs("t1"), "prepare")) != 1 || f.provider.count("t1/implementer") != 0 {
		t.Fatalf("fresh review lifecycle: %+v", reviews)
	}
}

func openReviewRequest(t *testing.T, f *fixture, a *attemptState, items []codex.Item) {
	if err := f.e.openStage(f.ctx, a, "review"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.reviewNotes(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: items}, f.clock.Now())
}

func TestRestartReviewSkipsUnansweredRuns(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a := seedReviewAttempt(t, f, nil)
	resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "Reviewing"})
	resp.Provider, resp.Model, resp.Account = "codex", "reviewer", "first"
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, resp, f.clock.Now().Add(time.Minute))
	first := a.runID
	next := resetReview(t, f)
	items := append(append([]codex.Item(nil), next.reviewPrior.conversation.Items...), codex.Item{Kind: "message", Role: "user", Text: reviewRestartMessage})
	openReviewRequest(t, f, next, items)
	// The continued run excludes its first cold-cache input; a target change
	// also excludes the following response's input, as for implement runs.
	resp.Usage.Input = 1000
	appendRestartEvent(t, f, next.runID, agent.ModelResponse, resp, f.clock.Now().Add(time.Minute))
	resp.Account = "second"
	appendRestartEvent(t, f, next.runID, agent.ModelResponse, resp, f.clock.Now().Add(2*time.Minute))
	answered := next.runID
	next = resetReview(t, f)
	if next.reviewPrior.runID != answered || next.reviewPrior.tokens != 12 || next.reviewPrior.duration != 3*time.Minute || next.reviewPrior.target != resp.Target() {
		t.Fatalf("repeated review budget/target: %+v", next.reviewPrior)
	}
	openReviewRequest(t, f, next, items)
	next = resetReview(t, f)
	if next.reviewPrior.runID != answered || next.reviewPrior.tokens != 12 {
		t.Fatalf("unanswered run displaced original: %+v", next.reviewPrior)
	}
	reviews := runsAt(f.runs("t1"), "review")
	if continuedID(reviews[1]) != first || continuedID(reviews[2]) != answered {
		t.Fatalf("process death lost review notes: %+v", reviews)
	}
	f.done()
	reviews = runsAt(f.runs("t1"), "review")
	if len(reviews) != 4 || continuedID(reviews[3]) != answered {
		t.Fatalf("wrong source after unanswered run: %+v", reviews)
	}
	if err := checkImplementOrder(taskAttemptRuns(f.runs("t1"))); err != nil {
		t.Fatal(err)
	}
}

func TestRestartCarriesReviewBudget(t *testing.T) {
	t.Parallel()
	for _, dimension := range []string{"remaining", "tokens", "duration"} {
		t.Run(dimension, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			a := seedReviewAttempt(t, f, nil)
			resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "Reviewing"})
			at := f.clock.Now().Add(time.Minute)
			if dimension == "tokens" {
				resp.Usage = codex.Usage{Input: f.deps.Limits.MaxTotalTokens}
			}
			if dimension == "duration" {
				at = f.clock.Now().Add(f.deps.Limits.MaxRunDuration)
			}
			appendRestartEvent(t, f, a.runID, agent.ModelResponse, resp, at)
			next := resetReview(t, f)
			spec := f.e.agentSpec(f.ctx, next, "reviewer")
			if spec.Limits.MaxTotalTokens != f.deps.Limits.MaxTotalTokens-(resp.Usage.Input-resp.Usage.CachedInput+resp.Usage.Output) || spec.Limits.MaxRunDuration != f.deps.Limits.MaxRunDuration-at.Sub(f.clock.Now()) {
				t.Fatalf("review limits: %+v", spec.Limits)
			}
			if dimension == "remaining" {
				// A cold-cache first response exceeds the remaining budget if input is counted.
				f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
					resp := passReview()
					resp.Usage = codex.Usage{Input: f.deps.Limits.MaxTotalTokens, Output: 3}
					return resp, nil
				})
				f.done()
				last := runsAt(f.runs("t1"), "review")[1]
				if last.Status != "succeeded" || last.Usage.Input != f.deps.Limits.MaxTotalTokens {
					t.Fatalf("continued input accounting: %+v", last)
				}
				return
			}
			out := f.e.attempt(f.ctx, f.task("t1"), next)
			if out.err != nil || out.event.Failure != graph.BudgetExhausted {
				t.Fatalf("review exhausted outcome: %+v", out)
			}
			reviews := runsAt(f.runs("t1"), "review")
			if len(reviews) != 2 || reviews[1].Failure != graph.BudgetExhausted || reviews[1].Usage != (store.Usage{}) || continuedID(reviews[1]) != a.runID || f.provider.count("t1/reviewer") != 0 {
				t.Fatalf("exhausted review called provider: %+v", reviews)
			}
		})
	}
}
