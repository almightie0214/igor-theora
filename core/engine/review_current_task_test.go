package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

// A reviewer packet names the current Task authority and every earlier run as history, never a stale snapshot.
func TestReviewCurrentTask(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"updated_scope", "unchanged_scope", "review_evidence"} {
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			checkReviewCurrentTask(t, name)
		}))
	}
	for _, tc := range []struct {
		name, file string
		changed    bool
		blocking   bool
	}{
		{"allowed_minor", "t1.txt", false, true},
		{"changed_outside_minor", "companion.txt", true, true},
		{"unchanged_outside_minor", "followup.txt", false, false},
		{"normalized_minor", `.\T1.TXT`, false, true},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			checkCurrentReviewScope(t, tc.file, tc.changed, tc.blocking)
		}))
	}
	for _, file := range []string{"", "/absolute.txt", `C:\absolute.txt`, "../outside.txt", `folder\..\outside.txt`} {
		t.Run("invalid_file/"+file, parallelFixtureBubble(func(t *testing.T) {
			checkCurrentReviewFile(t, file)
		}))
	}
}

func checkCurrentReviewFile(t *testing.T, file string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit_review", agent.Review{Verdict: "pass", Summary: "Checked", Prior: []agent.PriorFinding{}, Findings: []agent.Finding{{Severity: "minor", File: file, Summary: "Follow-up", Reason: "Evidence"}}})), nil
		}
		reason := "repository-relative"
		if file == "" {
			reason = "finding requires file"
		}
		requireText(t, req.Items[len(req.Items)-1].Output, "submit_review rejected:", reason)
		return passReview(), nil
	})
	f.done()
	if f.provider.count("t1/reviewer") != 2 || len(runsAt(f.runs("t1"), "implement")) != 1 {
		t.Fatalf("invalid file was not corrected within the review: %+v", f.runs("t1"))
	}
}

func checkReviewCurrentTask(t *testing.T, name string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	a, err := seedCurrentReview(t, f, name)
	if err != nil {
		t.Fatal(err)
	}
	if name == "review_evidence" {
		a.round = 2
		a.findings = []agent.Finding{{Severity: "blocking", Rule: "Current evidence required", File: "t1.txt", Summary: "Prior review issue", Reason: "Check current candidate"}}
		a.submit.Dispositions = []agent.Disposition{{Finding: 1, Action: "fixed", Reason: "Updated current candidate", Cause: "Missing current evidence at request assembly"}}
	}
	reviewed := false
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviewed = true
		checkCurrentReviewRequest(t, req, a, name)
		return passPacketReview(req), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if !reviewed || len(runsAt(f.runs("t1"), "review")) != 1 {
		t.Fatal("restarted attempt did not complete its reviewer request")
	}
}

func checkCurrentReviewScope(t *testing.T, file string, changed, blocking bool) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			initial := "t1.txt"
			if file == "t1.txt" {
				initial = "companion.txt" // Allowed alone must cover an unchanged file.
			}
			out := writeSubmit(initial, "initial\n")
			if changed {
				out.Items = append([]codex.Item{toolCall("write_file", map[string]any{"path": file, "content": "companion\n"})}, out.Items...)
			}
			return out, nil
		}
		requireText(t, requestText(req), "# Round 2", "# Findings", "Scope defect")
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "evidence documented\n"}), toolCall("submit", map[string]any{
			"summary": "Document evidence", "tests_run": []string{},
			"dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "Verified fixture requirement"}},
		})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		finding := agent.Finding{Severity: "minor", File: file, Summary: "Scope defect", Reason: "Needs evidence"}
		if n == 0 {
			return response(toolCall("submit_review", agent.Review{Verdict: "pass", Findings: []agent.Finding{finding}, Summary: "Checked", Prior: []agent.PriorFinding{}})), nil
		}
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Output, "submit_review rejected:", "blocking", "summary")
			finding.Severity, finding.Rule, finding.Trigger = "blocking", "Evidence required", "Review candidate without evidence"
			return response(toolCall("submit_review", agent.Review{Verdict: "changes_requested", Findings: []agent.Finding{finding}, Summary: "Needs evidence", Prior: []agent.PriorFinding{}})), nil
		}
		return passPacketReview(req), nil
	})
	f.done()
	wantRounds := 1
	if blocking {
		wantRounds = 2
	}
	runs := f.runs("t1")
	implements, reviews := runsAt(runs, "implement"), runsAt(runs, "review")
	if len(implements) != wantRounds || len(reviews) != wantRounds || f.task("t1").Attempt != 1 {
		t.Fatalf("scope review rounds: implement=%+v review=%+v task=%+v", implements, reviews, f.task("t1"))
	}
	if blocking && (reviews[0].Failure != graph.ReviewRejected || implements[1].Round != 2) {
		t.Fatalf("blocking submission did not open a fix round: %+v", runs)
	}
}

func seedCurrentReview(t *testing.T, f *fixture, name string) (*attemptState, error) {
	_, original := seedTaskImplementRun(t, f, "t1")
	if err := f.db.Tell(f.ctx, ref(original.task), "Only t1.txt is authorized", "human"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.implement(f.ctx, original); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, original, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, original, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, original, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	if name == "updated_scope" {
		patch := `{"id":"g1","update":[{"id":"t1","title":"Expanded task","spec":"Allow the approved companion change","allowed":["t1.txt","approved.txt"],"touches":["t1.txt","approved.txt"]}]}`
		if _, err := f.db.UpdateGoal(f.ctx, []byte(patch), "human"); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Tell(f.ctx, ref(original.task), "approved.txt is now authorized", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.e = New(f.e.deps)
	a, err := f.e.resume(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	if _, err := f.e.resumeTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	return a, nil
}

func checkCurrentReviewRequest(t *testing.T, req codex.Request, a *attemptState, name string) {
	packet := req.Items[0].Text
	requireText(t, packet, "# Goal", "ID: t1", "base_commit: "+a.base, "Diff: "+a.base+".."+a.candidate, "# Finish", "submit_review")
	if name == "updated_scope" {
		requireText(t, packet, "Title: Expanded task", "Allow the approved companion change", `Allowed paths: ["t1.txt","approved.txt"]`, "# Advisor history", "approved.txt is now authorized")
		current, _, _ := strings.Cut(packet, "# Advisor history")
		for _, old := range []string{"Implement t1", `Allowed paths: ["t1.txt"]`, "Only t1.txt is authorized"} {
			if strings.Contains(current, old) {
				t.Errorf("stale authority %q in reviewer packet: %s", old, packet)
			}
		}
	}
	if name == "unchanged_scope" {
		requireText(t, packet, "Title: t1", "Implement t1", `Allowed paths: ["t1.txt"]`, "# Advisor history", "Only t1.txt is authorized")
	}
	if name == "review_evidence" {
		requireText(t, packet, "Diff statistics:\nt1.txt\n\nCandidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)", "# Implementer claims", "Implement task", "# Implementer tests_run\n\n- fixture gate", "# Prior findings", `"severity":"blocking"`, "Prior review issue", "Dispositions:\n1. fixed: Updated current candidate", "cause: Missing current evidence at request assembly")
	}
}
