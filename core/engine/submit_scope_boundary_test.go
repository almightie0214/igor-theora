package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSubmitScopeResetBoundaries(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"before storage", "after storage", "compacted"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()
			checkScopeReset(t, cut)
		})
	}
}

func checkScopeReset(t *testing.T, cut string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/"}}}, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	writeScopeFile(t, a, "outside.txt", "change\n")
	submit := agent.Submit{Summary: "Check scope", TestsRun: []string{}}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit", submit)), nil
		}
		return codex.Response{}, context.Canceled
	})
	spec := scopeInterruptedRun(t, f, a, cut)
	wantNotices := 1
	if cut == "before storage" {
		wantNotices = 0
	}
	if got := scopeEventNotices(t, f); got != wantNotices {
		t.Fatalf("notices at cut: %d != %d", got, wantNotices)
	}
	continueScopeReset(t, f, a, cut, spec, submit)
}

func scopeInterruptedRun(t *testing.T, f *fixture, a *attemptState, cut string) agent.Spec {
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if cut == "before storage" {
		sink := spec.Sink
		spec.Sink = func(kind string, data json.RawMessage) error {
			if kind == agent.ToolResult && strings.Contains(string(data), "submit scope notice: ") {
				return errors.New("interrupted before notice storage")
			}
			return sink(kind, data)
		}
	}
	result, err := agent.Run(f.ctx, spec)
	if err == nil || result.Submit != nil || len(f.calls("Capture")) != 0 {
		t.Fatalf("interruption accepted submit or captured: %+v %v", result, err)
	}
	return spec
}

func continueScopeReset(t *testing.T, f *fixture, a *attemptState, cut string, spec agent.Spec, submit agent.Submit) {
	if cut == "compacted" {
		// The last main request is the restart snapshot. Like compaction, it
		// replaces the old dialogue, while leaving original DB events intact.
		appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Model: "implementer", Items: []codex.Item{
			{Kind: "message", Role: "user", Text: spec.Packet},
			{Kind: "message", Role: "user", Text: "# Checkpoint\nContinue checking changes."},
		}}, f.clock.Now())
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.entry != "implement" || next.base != a.base {
		t.Fatalf("restart lost implement boundary: %+v", next)
	}
	prior := itemsText(next.conversation.Items)
	if cut == "after storage" {
		requireText(t, prior, "submit scope notice: ")
	}
	if cut == "compacted" {
		requireText(t, prior, "# Checkpoint")
		if strings.Contains(prior, "submit scope notice: ") {
			t.Fatal("compacted dialogue still contains the notice")
		}
	}
	first := f.provider.count("t1/implementer")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > first {
			if cut != "before storage" || n != first+1 {
				t.Errorf("stored notice blocked again: %s response %d", cut, n)
			}
			requireText(t, itemsText(req.Items), "submit scope notice: ", "outside.txt")
		}
		return response(toolCall("submit", submit)), nil
	})
	f.done()
	wantCalls := first + 1
	if cut == "before storage" {
		wantCalls++
	}
	if f.provider.count("t1/implementer") != wantCalls || scopeEventNotices(t, f) != 1 || f.task("t1").Attempt != 1 {
		t.Fatal("restart did not use durable notice exactly once in the same attempt")
	}
}

func scopeEventNotices(t *testing.T, f *fixture) int {
	n := 0
	for _, run := range f.runs("t1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != agent.ToolResult {
				continue
			}
			var item codex.Item
			if err := json.Unmarshal([]byte(event.Payload), &item); err != nil {
				t.Fatal(err)
			}
			if item.Name == "submit" && strings.HasPrefix(item.Output, "submit scope notice: ") {
				n++
			}
		}
	}
	return n
}

func TestSubmitScopeReviewFlow(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"grounds", "revert", "spec exception", "missing"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/main.go"}}}, nil)
			installScopeFlow(t, f, mode)
			f.done()
			checkScopeFlow(t, f, mode)
		})
	}
}

func scopeFlowSubmit(mode string) agent.Submit {
	s := agent.Submit{Summary: "Check scope", TestsRun: []string{"fixture"}}
	if mode == "grounds" {
		s.Adjacent = []agent.Adjacent{{File: "src/setup_test.go", Rule: "1", Reason: "Fixture required by the Task contract change"}}
	}
	if mode == "spec exception" {
		s.Summary = "src/setup_test.go: explicit Task spec fixture exception"
	}
	return s
}

func installScopeFlow(t *testing.T, f *fixture, mode string) {
	if mode == "spec exception" {
		scopeSQL(t, f, "UPDATE tasks SET spec=? WHERE goal_id='g1' AND id='t1'", "Implement t1. Explicit exception: src/setup_test.go fixture may also change.")
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return allowedWrites([]string{"src/main.go", "src/setup_test.go"}, nil), nil
		}
		if n == 1 {
			requireText(t, itemsText(req.Items), "Not submitted yet", "submit scope notice: ", "src/setup_test.go")
			if f.provider.count("t1/reviewer") != 0 {
				t.Error("review began before resubmission")
			}
			var calls []codex.Item
			if mode == "revert" {
				calls = append(calls, toolCall("delete_file", map[string]string{"path": "src/setup_test.go"}))
			}
			return response(append(calls, toolCall("submit", scopeFlowSubmit(mode)))...), nil
		}
		requireText(t, itemsText(req.Items), "# Findings", "Missing file grounds")
		if mode != "missing" || n != 2 || f.task("t1").MergedCommit != "" || f.publishedHead() != f.base {
			t.Error("review rejection ignored or scope notice repeated")
		}
		s := scopeFlowSubmit("grounds")
		s.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Added file-specific fixture grounds"}}
		return response(toolCall("write_file", map[string]string{"path": "src/main.go", "content": "fixed\n"}), toolCall("submit", s)), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkScopeReviewPacket(t, f, req, mode, n)
		if mode == "missing" && n == 0 {
			return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Requires file grounds", Findings: []agent.Finding{
				{Severity: "blocking", File: "src/setup_test.go", Summary: "Missing file grounds", Reason: "No adjacent grounds or spec exception"},
			}})), nil
		}
		if n > 0 {
			return passReview(1), nil
		}
		return passReview(), nil
	})
}

func checkScopeReviewPacket(t *testing.T, f *fixture, req codex.Request, mode string, n int) {
	packet := req.Items[0].Text
	if mode == "revert" {
		if strings.Contains(packet, "src/setup_test.go") || strings.Contains(packet, "# Changes outside allowed paths") {
			t.Error("reverted change reached reviewer", packet)
		}
	} else if mode == "grounds" || n > 0 {
		requireText(t, packet, "src/setup_test.go [test] — rule 1: Fixture required by the Task contract change")
	} else {
		requireText(t, packet, "src/setup_test.go [test] — 근거 없음")
		if mode == "spec exception" {
			requireText(t, packet, "Explicit exception: src/setup_test.go fixture may also change.", "src/setup_test.go: explicit Task spec fixture exception")
		}
	}
	base, candidate, ok := strings.Cut(packetValue(packet, "Diff: "), "..")
	if !ok {
		t.Fatal("review packet lacks actual candidate diff")
	}
	checkScopeFiles(t, f, base, candidate, mode)
}

func checkScopeFiles(t *testing.T, f *fixture, base, candidate, mode string) {
	files, err := f.git.ChangedFiles(f.ctx, base, candidate)
	want := []string{"src/main.go", "src/setup_test.go"}
	if mode == "revert" {
		want = want[:1]
	}
	if err != nil || !slices.Equal(files, want) {
		t.Fatalf("candidate files = %v, want %v: %v", files, want, err)
	}
}

func checkScopeFlow(t *testing.T, f *fixture, mode string) {
	wantImplement, wantReview := 2, 1
	if mode == "missing" {
		wantImplement, wantReview = 3, 2
	}
	if f.provider.count("t1/implementer") != wantImplement || f.provider.count("t1/reviewer") != wantReview || scopeEventNotices(t, f) != 1 {
		t.Fatal("notice/resubmission/review counts differ")
	}
	for _, run := range f.runs("t1") {
		switch run.Stage {
		case "implement":
			checkScopeStoredSubmit(t, run.Result, mode, run.Round)
		case "capture":
			var value attemptRunResult
			if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
				t.Fatal(err)
			}
			checkScopeFiles(t, f, run.BaseCommit, value.CandidateCommit, mode)
		case "review":
			checkScopeStoredReview(t, run, mode)
		}
	}
	checkScopeFiles(t, f, f.base, f.task("t1").MergedCommit, mode)
}

func checkScopeStoredReview(t *testing.T, run store.Run, mode string) {
	var review agent.Review
	if err := json.Unmarshal([]byte(run.Result), &review); err != nil {
		t.Fatal(err)
	}
	if mode == "missing" && run.Round == 1 {
		want := agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Requires file grounds", Findings: []agent.Finding{
			{Severity: "blocking", File: "src/setup_test.go", Summary: "Missing file grounds", Reason: "No adjacent grounds or spec exception"},
		}}
		if !reflect.DeepEqual(review, want) || run.Failure != graph.ReviewRejected || run.Status != "failed" {
			t.Fatalf("missing grounds rejection was lost: %+v %+v", run, review)
		}
	} else if review.Verdict != "pass" || run.Status != "succeeded" {
		t.Fatalf("review did not pass: %+v %+v", run, review)
	}
}

func checkScopeStoredSubmit(t *testing.T, data, mode string, round int) {
	var got agent.Submit
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatal(err)
	}
	want := scopeFlowSubmit(mode)
	if mode == "missing" && round > 1 {
		want = scopeFlowSubmit("grounds")
		want.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Added file-specific fixture grounds"}}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored submit = %+v, want %+v", got, want)
	}
}
