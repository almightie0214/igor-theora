package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"reflect"
	"slices"
	"strings"
	"testing"
)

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
		s.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Added file-specific fixture grounds", Cause: "Fixture changes lacked grounds in submit; all changed files now have grounds"}}
		return response(toolCall("write_file", map[string]string{"path": "src/main.go", "content": "fixed\n"}), toolCall("submit", s)), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkScopeReviewPacket(t, f, req, mode, n)
		if mode == "missing" && n == 0 {
			return response(toolCall("submit_review", agent.Review{Prior: []agent.PriorFinding{}, Verdict: "changes_requested", Summary: "Requires file grounds", Findings: []agent.Finding{
				{Severity: "blocking", Rule: "DESIGN §3.5 requires file-specific grounds", File: "src/setup_test.go", Summary: "Missing file grounds", Reason: "No adjacent grounds or spec exception", Trigger: "Submit changes to src/setup_test.go without grounds"},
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
			{Severity: "blocking", Rule: "DESIGN §3.5 requires file-specific grounds", File: "src/setup_test.go", Summary: "Missing file grounds", Reason: "No adjacent grounds or spec exception", Trigger: "Submit changes to src/setup_test.go without grounds"},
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
		want.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Added file-specific fixture grounds", Cause: "Fixture changes lacked grounds in submit; all changed files now have grounds"}}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored submit = %+v, want %+v", got, want)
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
