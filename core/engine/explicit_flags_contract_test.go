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

	// GoalReview task with numeric ID (NOT "goal-review") runs full goal_review -> fix -> pass with goal_assets.
	f := newFixture(t, nil, nil)
	f.goalID = "G-2"
	tasks := []graph.Task{
		{GoalID: "G-2", ID: "T-1", Title: "T1", Spec: "Implement T-1", Status: graph.ReadyStatus, Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}},
		{GoalID: "G-2", ID: "T-2", Title: "T2", Spec: "Implement T-2", Status: graph.ReadyStatus, Touches: []string{"t2.txt"}, Allowed: []string{"t2.txt"}},
		{GoalID: "G-2", ID: "T-3", Title: "Goal 최종 검토", Spec: "Review all", Status: graph.Pending, Touches: []string{"t1.txt", "t2.txt"}, Allowed: []string{"t1.txt", "t2.txt"}, GoalReview: true},
	}
	edges := []graph.Edge{
		{GoalID: "G-2", From: "T-1", To: "T-3"},
		{GoalID: "G-2", From: "T-2", To: "T-3"},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "G-2", Title: "Custom Goal", Spec: "Goal spec"}, tasks, edges))
	ctrl, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "goal", Action: "start", Target: "G-2", ExpectedGeneration: ctrl.Generation})
	designOK(t, err)

	// t1 saves a skill candidate so goalFixAssets builds a review asset root under T-3/reviews/.
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(
				toolCall("write_file", map[string]any{"path": "t1.txt", "content": "one\n"}),
				toolCall("save_skill", map[string]any{"role": "implementer", "name": "s1", "description": "desc", "body": "body"}),
			), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "t1 done", "tests_run": []string{}})), nil
	})
	f.provider.set("T-2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t2.txt", "two\n"), nil
	})
	var reviewPacket, fixImplPacket string
	f.provider.set("T-3/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Goal review\n") {
			reviewPacket = requestText(req)
			return goalFileFindings("t1.txt"), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("T-3/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	got := f.task("T-3")
	if got.Status != graph.Done || !got.GoalReview {
		t.Fatalf("GoalReview task did not complete: %+v", got)
	}
	if !strings.Contains(reviewPacket, "ID: T-3") || strings.Contains(reviewPacket, "ID: goal-review") {
		t.Fatalf("goalReviewPacket used wrong ID: %s", reviewPacket)
	}
	if !strings.Contains(fixImplPacket, "# Goal review evidence") {
		t.Fatalf("implementAssetSpec omitted Goal review evidence for GoalReview task; packet=%q", fixImplPacket)
	}
	reviewsDir := filepath.Join(f.dir, ".theora", "agent-assets", "G-2", "T-3", "reviews")
	entries, err := os.ReadDir(reviewsDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("goalFixAssets did not write under T-3/reviews: err=%v entries=%v", err, entries)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "agent-assets", "G-2", "goal-review")); !os.IsNotExist(err) {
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
			name: "unregistered draft depending on cross-goal review task",
			card: map[string]any{
				"title": "Next", "spec": "Next spec",
				"tasks": []any{
					map[string]any{"title": "T1", "spec": "s", "touches": []string{"core/x.go"}, "deps": []string{"G-2/T-2"}},
					map[string]any{"title": "T2", "spec": "s", "touches": []string{"core/y.go"}, "deps": []string{"G-2/T-1"}},
				},
			},
			want: "warning: width: tasks 2 chain 1 start 0 review-deps 1",
			warn: true,
		},
		{
			name: "unregistered draft depending only on ordinary cross-goal task",
			card: map[string]any{
				"title": "Clean", "spec": "Clean spec",
				"tasks": []any{
					map[string]any{"title": "T1", "spec": "s", "touches": []string{"core/x.go"}, "deps": []string{"G-2/T-1"}},
					map[string]any{"title": "T2", "spec": "s", "touches": []string{"core/y.go"}},
				},
			},
			want: "width: tasks 2 chain 1 start 1 review-deps 0",
			warn: false,
		},
		{
			name: "registered Goal update draft excludes own review task and counts cross-goal review dep",
			card: map[string]any{
				"id": "G-3", "title": "Existing updated", "spec": "Existing spec",
				"tasks": []any{
					map[string]any{"id": "T-3", "title": "A", "spec": "A", "touches": []string{"core/b.go"}},
					map[string]any{"title": "B", "spec": "B", "touches": []string{"core/c.go"}, "deps": []string{"G-2/T-2"}},
					map[string]any{"id": "T-4", "title": "Goal 최종 검토", "spec": "Review", "touches": []string{"core/"}, "deps": []string{"T-3", "2"}},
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
		{GoalID: "G-2", ID: "T-1", Title: "Build", Spec: "Build", Status: graph.ReadyStatus, Touches: []string{"core/a.go"}, Allowed: []string{"core/"}},
		{GoalID: "G-2", ID: "T-2", Title: "Goal 최종 검토", Spec: "Review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "G-2", Title: "Prior", Spec: "Prior"}, priorTasks, []graph.Edge{{GoalID: "G-2", From: "T-1", To: "T-2"}}))
	existingTasks := []graph.Task{
		{GoalID: "G-3", ID: "T-3", Title: "A", Spec: "A", Status: graph.ReadyStatus, Touches: []string{"core/b.go"}, Allowed: []string{"core/"}},
		{GoalID: "G-3", ID: "T-4", Title: "Goal 최종 검토", Spec: "Review", Status: graph.Pending, Touches: []string{"core/"}, Allowed: []string{"core/"}, GoalReview: true},
	}
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: "G-3", Title: "Existing", Spec: "Existing"}, existingTasks, []graph.Edge{{GoalID: "G-3", From: "T-3", To: "T-4"}}))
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
