package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestExplicitGoalAndReviewFlags(t *testing.T) {
	synctest.Test(t, bubbleExplicitGoalAndReviewFlags)
}

func bubbleExplicitGoalAndReviewFlags(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// Custom-ID GoalReview task (NOT "goal-review") runs full goal_review -> fix -> pass with goal_assets.
	f := newFixture(t, nil, nil)
	f.goalID = "custom-goal"
	tasks := []graph.Task{
		{GoalID: "custom-goal", ID: "t1", Title: "T1", Spec: "Implement t1", Status: graph.ReadyStatus, Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}},
		{GoalID: "custom-goal", ID: "t2", Title: "T2", Spec: "Implement t2", Status: graph.ReadyStatus, Touches: []string{"t2.txt"}, Allowed: []string{"t2.txt"}},
		{GoalID: "custom-goal", ID: "final-check", Title: "Goal 최종 검토", Spec: "Review all", Status: graph.Pending, Touches: []string{"t1.txt", "t2.txt"}, Allowed: []string{"t1.txt", "t2.txt"}, GoalReview: true},
	}
	edges := []graph.Edge{
		{GoalID: "custom-goal", From: "t1", To: "final-check"},
		{GoalID: "custom-goal", From: "t2", To: "final-check"},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "custom-goal", Title: "Custom Goal", Spec: "Goal spec"}, tasks, edges))
	ctrl, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "goal", Action: "start", Target: "custom-goal", ExpectedGeneration: ctrl.Generation})
	designOK(t, err)

	// t1 saves a skill candidate so goalFixAssets builds a review asset root under final-check/reviews/.
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(
				toolCall("write_file", map[string]any{"path": "t1.txt", "content": "one\n"}),
				toolCall("save_skill", map[string]any{"role": "implementer", "name": "s1", "description": "desc", "body": "body"}),
			), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "t1 done", "tests_run": []string{}})), nil
	})
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t2.txt", "two\n"), nil
	})
	var reviewPacket, fixImplPacket string
	f.provider.set("final-check/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Goal review\n") {
			reviewPacket = requestText(req)
			return goalFileFindings("t1.txt"), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("final-check/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			fixImplPacket = requestText(req)
		}
		return response(
			toolCall("write_file", map[string]any{"path": "t1.txt", "content": "one\nfooter\n"}),
			toolCall("submit", map[string]any{
				"summary":      "fix finding",
				"tests_run":    []string{},
				"dispositions": []map[string]any{{"finding": 1, "action": "fixed", "cause": "missing footer", "reason": "added footer"}},
			}),
		), nil
	})

	f.done()
	got := f.task("final-check")
	if got.Status != graph.Done || !got.GoalReview {
		t.Fatalf("custom GoalReview task did not complete: %+v", got)
	}
	if !strings.Contains(reviewPacket, "ID: final-check") || strings.Contains(reviewPacket, "ID: goal-review") {
		t.Fatalf("goalReviewPacket used wrong ID: %s", reviewPacket)
	}
	if !strings.Contains(fixImplPacket, "# Goal review evidence") {
		t.Fatalf("implementAssetSpec omitted Goal review evidence for custom-ID review task; packet=%q", fixImplPacket)
	}
	reviewsDir := filepath.Join(f.dir, ".theora", "agent-assets", "custom-goal", "final-check", "reviews")
	entries, err := os.ReadDir(reviewsDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("goalFixAssets did not write under final-check/reviews: err=%v entries=%v", err, entries)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "agent-assets", "custom-goal", "goal-review")); !os.IsNotExist(err) {
		t.Fatalf("hardcoded goal-review asset path still created: %v", err)
	}
}

func TestDraftCrossReviewWidth(t *testing.T) {
	cases := []struct {
		name string
		card map[string]any
		want string
		warn bool
	}{
		{
			name: "unregistered draft depending on custom-ID cross-goal review task",
			card: map[string]any{
				"id": "next", "title": "Next", "spec": "Next spec",
				"tasks": []any{
					map[string]any{"id": "t1", "title": "T1", "spec": "s", "touches": []string{"core/x.go"}, "deps": []string{"prior/final-check"}},
					map[string]any{"id": "t2", "title": "T2", "spec": "s", "touches": []string{"core/y.go"}, "deps": []string{"prior/build"}},
				},
			},
			want: "warning: width: tasks 2 chain 1 start 0 review-deps 1",
			warn: true,
		},
		{
			name: "unregistered draft depending only on ordinary cross-goal task",
			card: map[string]any{
				"id": "clean", "title": "Clean", "spec": "Clean spec",
				"tasks": []any{
					map[string]any{"id": "t1", "title": "T1", "spec": "s", "touches": []string{"core/x.go"}, "deps": []string{"prior/build"}},
					map[string]any{"id": "t2", "title": "T2", "spec": "s", "touches": []string{"core/y.go"}},
				},
			},
			want: "width: tasks 2 chain 1 start 1 review-deps 0",
			warn: false,
		},
		{
			name: "registered Goal update draft excludes own custom-ID review task and counts cross-goal review dep",
			card: map[string]any{
				"id": "existing", "title": "Existing updated", "spec": "Existing spec",
				"tasks": []any{
					map[string]any{"id": "a", "title": "A", "spec": "A", "touches": []string{"core/b.go"}},
					map[string]any{"id": "b", "title": "B", "spec": "B", "touches": []string{"core/c.go"}, "deps": []string{"prior/final-check"}},
					map[string]any{"id": "rev", "title": "Goal 최종 검토", "spec": "Review", "touches": []string{"core/"}, "deps": []string{"a", "b"}},
				},
			},
			want: "warning: width: tasks 2 chain 1 start 1 review-deps 1",
			warn: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDesignFixture(t, nil)
				seedDraftWidthGoals(t, f)
				checkDraftWidthMatchesPacket(t, f, tc.card, tc.want, tc.warn)
			})
		})
	}
}

func seedDraftWidthGoals(t *testing.T, f *fixture) {
	t.Helper()
	priorTasks := []graph.Task{
		{GoalID: "prior", ID: "build", Title: "Build", Spec: "Build", Status: graph.ReadyStatus, Touches: []string{"core/a.go"}, Allowed: []string{"core/"}},
		{GoalID: "prior", ID: "final-check", Title: "Goal 최종 검토", Spec: "Review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "prior", Title: "Prior", Spec: "Prior"}, priorTasks, []graph.Edge{{GoalID: "prior", From: "build", To: "final-check"}}))
	existingTasks := []graph.Task{
		{GoalID: "existing", ID: "a", Title: "A", Spec: "A", Status: graph.ReadyStatus, Touches: []string{"core/b.go"}, Allowed: []string{"core/"}},
		{GoalID: "existing", ID: "rev", Title: "Goal 최종 검토", Spec: "Review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "existing", Title: "Existing", Spec: "Existing"}, existingTasks, []graph.Edge{{GoalID: "existing", From: "a", To: "rev"}}))
}

func checkDraftWidthMatchesPacket(t *testing.T, f *fixture, card map[string]any, want string, warn bool) {
	t.Helper()
	chatID, err := f.db.AddDesignChat(f.ctx, "sandbox", nil, f.clock.Now())
	designOK(t, err)
	in, err := f.db.AcceptDesignTurn(f.ctx, chatID, store.DesignTurnInput{Text: "check width", ScopeMode: "sandbox"}, f.clock.Now())
	designOK(t, err)
	rawGoal, err := json.Marshal(card)
	designOK(t, err)
	design := "# Design\n"
	actions := designActions{e: f.e, ctx: f.ctx, chat: chatID, turn: in.ID}
	out, err := actions.SaveDraft(agent.DraftArguments{Design: &design, Goal: rawGoal})
	designOK(t, err)
	if !strings.Contains(out, want) {
		t.Fatalf("SaveDraft width mismatch:\ngot:  %s\nwant: %s", out, want)
	}
	if !warn && strings.Contains(out, "warning: width:") {
		t.Fatalf("SaveDraft emitted unexpected width warning: %s", out)
	}
	drafts, err := f.db.DesignDrafts(f.ctx, chatID)
	designOK(t, err)
	if len(drafts) != 1 {
		t.Fatalf("expected 1 draft, got %d", len(drafts))
	}
	chat := store.DesignChat{ID: chatID, DraftID: drafts[0].ID, Revision: drafts[0].Revision, Draft: drafts[0].Body}
	packet, err := f.e.designReviewPacket(f.ctx, &attemptState{base: f.base}, chat, nil, nil, store.DesignTurn{Answer: "ready"}, nil)
	designOK(t, err)
	if !strings.Contains(packet, "# Graph width\n초안 "+drafts[0].ID+" r1 (엔진 계산)\n"+want+"\n") {
		t.Fatalf("designReviewPacket width mismatch:\nwant line: %s\npacket:\n%s", want, packet)
	}
}
