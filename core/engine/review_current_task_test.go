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
