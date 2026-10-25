package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestReviewCurrentTask(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"updated_scope", "unchanged_scope", "different_base", "invalid_packet", "review_evidence"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkReviewCurrentTask(t, name)
		})
	}
}

func checkReviewCurrentTask(t *testing.T, name string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}}}, nil)
	a, err := seedCurrentReview(t, f, name)
	if name == "invalid_packet" {
		if err == nil || !strings.Contains(err.Error(), "invalid implement packet") {
			t.Fatalf("invalid implementation packet accepted: %v", err)
		}
		if f.provider.count("t1/reviewer") != 0 {
			t.Fatal("invalid packet reached reviewer")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if a.packetContext == "" || !strings.Contains(a.packetContext, "Only t1.txt is authorized") {
		t.Fatal("fixture did not restore the original implementation context")
	}
	if name == "different_base" {
		a.base = f.commit(map[string]string{"upstream.txt": "new base\n"})
		f.moveMain(a.base)
		if err := f.e.taskPacket(f.ctx, a); err != nil {
			t.Fatal(err)
		}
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
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if !reviewed || len(runsAt(f.runs("t1"), "review")) != 1 {
		t.Fatal("restored attempt did not complete its reviewer request")
	}
}

func seedCurrentReview(t *testing.T, f *fixture, name string) (*attemptState, error) {
	_, original := seedTaskImplementRun(t, f, "t1")
	original.packet.Operator = &agent.OperatorAnswer{Question: "Initial scope?", Answer: "Only t1.txt is authorized"}
	appendRestartEvent(t, f, original.runID, "note", map[string]any{"operator_answer": original.packet.Operator}, f.clock.Now())
	if err := f.e.implement(f.ctx, original); err != nil {
		t.Fatal(err)
	}
	id := original.runID
	if err := f.e.closeStage(f.ctx, original, nil, ""); err != nil {
		t.Fatal(err)
	}
	if name == "invalid_packet" {
		appendRestartEvent(t, f, id, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "# Goal\ninvalid packet without base or Finish"}}}, f.clock.Now())
	}
	if name == "updated_scope" {
		patch := `{"id":"g1","update":[{"id":"t1","title":"Expanded task","spec":"Allow the approved companion change","allowed":["t1.txt","approved.txt"],"touches":["t1.txt","approved.txt"]}]}`
		if _, err := f.db.UpdateGoal(f.ctx, []byte(patch), "human"); err != nil {
			t.Fatal(err)
		}
		appendRestartEvent(t, f, id, "note", map[string]any{"operator_answer": agent.OperatorAnswer{Question: "Expand scope?", Answer: "approved.txt is now authorized"}}, f.clock.Now())
	}
	return f.e.restartAttempt(f.ctx, f.task("t1"))
}

func checkCurrentReviewRequest(t *testing.T, req codex.Request, a *attemptState, name string) {
	packet := req.Items[0].Text
	requireText(t, packet, "# Goal", "ID: t1", "base_commit: "+a.base, "Diff: "+a.base+".."+a.candidate, "# Finish", "submit_review")
	if name == "updated_scope" {
		requireText(t, packet, "Title: Expanded task", "Allow the approved companion change", `Allowed paths: ["t1.txt","approved.txt"]`, "# Operator answer", "Question: Expand scope?", "Answer: approved.txt is now authorized")
		for _, old := range []string{"Implement t1", `Allowed paths: ["t1.txt"]`, "Only t1.txt is authorized"} {
			if strings.Contains(packet, old) {
				t.Errorf("stale authority %q in reviewer packet: %s", old, packet)
			}
		}
	}
	if name == "unchanged_scope" {
		requireText(t, packet, "Title: t1", "Implement t1", `Allowed paths: ["t1.txt"]`, "# Operator answer", "Only t1.txt is authorized")
	}
	if name == "different_base" && strings.Contains(packet, "base_commit: "+a.packetBase+"\n") {
		t.Error("review reused implementation context from a different base")
	}
	if name == "review_evidence" {
		requireText(t, packet, "Diff statistics:\nt1.txt\n\nGate results:\n"+a.gateOutput, `["fixture" "pass"]: exit 0`, "# Implementer claims", "Implement task", "# Prior findings", `"severity":"blocking"`, "Prior review issue", "Dispositions:\n1. fixed: Updated current candidate", "cause: Missing current evidence at request assembly")
	}
}
