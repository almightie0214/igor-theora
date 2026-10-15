package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const reviewDraftText = "# 結果\n保存した設計の原文\n"

func queueDesignReview(t *testing.T, f *fixture, chat int64, proposal *agent.DraftAction) store.DesignTurn {
	request := queueDesign(t, f, chat, "登録してください")
	card := draftGoal("draft")
	card["design"] = reviewDraftText
	if _, err := f.db.SaveDesignDraft(f.ctx, request.ChatID, []byte(briefJSON(card)), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: int(request.ID), StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	value := &agent.MaestroResult{Text: "依頼した設計者の回答", DraftAction: proposal}
	if err := f.db.SetDesignRunResult(f.ctx, id, value, store.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurnThen(f.ctx, request.ID, id, value.Text, store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "review", Text: "engine review text"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", briefJSON(value), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	turn, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || turn == nil || turn.Kind != "review" {
		t.Fatal(turn, err)
	}
	return *turn
}

func designReviewResponse() codex.Response {
	r := response(toolCall("submit_review", agent.Review{
		Verdict: "changes_requested", Summary: "直してください", Prior: []agent.PriorFinding{},
		Findings: []agent.Finding{
			{Severity: "blocking", File: "design.md", Line: 12, Summary: "結果を訂正", Reason: "ユーザーの決定と異なる"},
			{Severity: "minor", File: "card.json", Summary: "説明を追加", Reason: "情報が不足"},
		},
	}))
	r.Provider, r.Model = "codex", "reviewer"
	return r
}

func TestDesignReviewChanges(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	addReviewOpenTasks(t, f)
	chat := addReviewUserAttachment(t, f)
	turn := queueDesignReview(t, f, chat, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	packet := make(chan string, 1)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkDesignReviewRequest(t, req)
		packet <- req.Items[0].Text
		return designReviewResponse(), nil
	})
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
	checkReviewPacket(t, <-packet)
	checkDesignReviewChanges(t, f, turn)
	checkDesignReviewRun(t, f, turn.ChatID)
	checkDesignReviewUnregistered(t, f, turn.ChatID)
}

func checkDesignReviewChanges(t *testing.T, f *fixture, turn store.DesignTurn) {
	row := readDesignTurn(t, f, turn)
	body := "1. [blocking] design.md:12 — 結果を訂正\nユーザーの決定と異なる\n2. [minor] card.json — 説明を追加\n情報が不足\n리뷰 요약: 直してください"
	if row.Answer != "설계 리뷰 r1: 수정 요청 — blocking 1, minor 1\n"+body || row.Error != "" || row.AnsweredModel != "codex/reviewer" || row.ContextWindow != 166667 {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || next == nil || next.Kind != "revise" || next.Text != fmt.Sprintf("# Review findings\n설계 리뷰 r1 (run %d)의 지적을 반영한다.\n%s", run.ID, body) {
		t.Fatal(next, err)
	}
}

func checkDesignReviewRun(t *testing.T, f *fixture, chat int64) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Attempt != 0 || run.Round != 1 || run.Status != "succeeded" || run.BaseCommit != f.base || run.Worktree != f.e.designTree(chat) || run.Usage.Input != 5 {
		t.Fatal(run, err)
	}
	var result designReviewResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.Revision != 1 || result.Goal != "draft" || result.Review == nil || len(result.Review.Findings) != 2 {
		t.Fatal(result, err)
	}
}

func checkDesignReviewUnregistered(t *testing.T, f *fixture, chatID int64) {
	chat, _, err := f.db.DesignChat(f.ctx, chatID)
	if err != nil || chat.GoalID != "" || chat.RegisteringRevision != nil {
		t.Fatal(chat, err)
	}
	if _, err := f.db.Goal(f.ctx, "draft"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func addReviewUserAttachment(t *testing.T, f *fixture) int64 {
	chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "最初の決定", Attachments: []store.DesignAttachment{{Name: "decision.txt", Mime: "text/plain", Data: []byte("PRIVATE-ATTACHMENT-BODY")}}}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurn(f.ctx, turn, run, "OLD-DESIGNER-ANSWER", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, run, "succeeded", "", "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return chat
}

func addReviewOpenTasks(t *testing.T, f *fixture) {
	for i := 0; i < 42; i++ {
		id := fmt.Sprintf("open-%d", i)
		tasks := []graph.Task{{ID: "build", Title: "独立作業", Spec: "NONOVERLAP-SPEC", Touches: []string{"elsewhere/"}, Allowed: []string{"elsewhere/"}}}
		var edges []graph.Edge
		if i == 0 {
			tasks = []graph.Task{
				{ID: "build", Title: "競合作業", Spec: "OVERLAP-SPEC", Touches: []string{"elsewhere/"}, Allowed: []string{`core\engine\`}},
				{ID: "global", Title: "全体作業", Spec: "EMPTY-TOUCHES-SPEC"},
			}
			edges = []graph.Edge{{GoalID: id, From: "build", To: "global"}}
		}
		for j := range tasks {
			tasks[j].GoalID, tasks[j].Status = id, graph.Pending
		}
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: "開いているGoal", Spec: "goal"}, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
}

func checkDesignReviewRequest(t *testing.T, req codex.Request) {
	if req.Model != "reviewer" || req.Provider != "codex" {
		t.Error(req.Model, req.Provider)
	}
	names := make(map[string]bool)
	for _, tool := range req.Tools {
		names[tool.Name] = true
	}
	if !names["submit_review"] || names["reply"] || names["save_draft"] || names["write_file"] {
		t.Error(names)
	}
}

func checkReviewPacket(t *testing.T, packet string) {
	last := -1
	for _, heading := range []string{"# Design review\n", "# Design\n", "# Goal card\n", "# Open tasks\n", "# User messages\n", "# Designer reply\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order: %s", heading, packet)
		}
		last = at
	}
	for _, text := range []string{reviewDraftText, "Goal draft, 초안 r1, main ", "REVIEW-PROTOCOL 0절", "open-0", "open-41", "touches [elsewhere/]", `allowed [core\engine\]`, "deps [open-0/build]", "OVERLAP-SPEC", "EMPTY-TOUCHES-SPEC", "goal-review", "最初の決定", "decision.txt", "登録してください", "依頼した設計者の回答"} {
		if !strings.Contains(packet, text) {
			t.Errorf("packet missing %q", text)
		}
	}
	for _, text := range []string{"NONOVERLAP-SPEC", "engine review text", "# Prior findings", "PRIVATE-ATTACHMENT-BODY", "OLD-DESIGNER-ANSWER"} {
		if strings.Contains(packet, text) {
			t.Errorf("packet contains %q", text)
		}
	}
	_, card, _ := strings.Cut(packet, "# Goal card\n")
	card, _, _ = strings.Cut(card, "\n# Open tasks")
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(card), &fields); err != nil || fields["design"] != nil || string(fields["id"]) != `"draft"` {
		t.Fatal(card, err)
	}
}

func TestDesignReviewPrior(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	first := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
	revise, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || revise == nil {
		t.Fatal(revise, err)
	}
	// Close the synthetic designer turn in store; the actual revise lifecycle is review-request's scope.
	if err := f.db.AnswerDesignTurn(f.ctx, revise.ID, 0, "engine-only answer", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	second := queueDesignReview(t, f, first.ChatID, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 2})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		text := briefJSON(req.Items)
		if n == 1 {
			packet := req.Items[0].Text
			if !strings.Contains(packet, "# Prior findings\n1. [blocking] design.md:12") || !strings.Contains(packet, "2. [minor] card.json") {
				t.Error(packet)
			}
			users, _, _ := strings.Cut(strings.Split(packet, "# User messages\n")[1], "# Designer reply")
			if strings.Contains(users, "# Review findings") || strings.Contains(users, "engine-only") || strings.Contains(users, "engine review text") {
				t.Error(users)
			}
			return passReview(), nil // Missing dispositions must be rejected, not accepted as PASS.
		}
		if n != 2 || !strings.Contains(text, "submit_review rejected: prior must cover every previous finding exactly once") {
			t.Error(n, text)
		}
		return passReview(1, 2), nil
	})
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, second)
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Round != 2 || run.Status != "succeeded" || row.Answer != "설계 리뷰 r2: PASS. Verified diff\n\n엔진에 등록 기능이 없어 등록하지 않았습니다." || f.provider.count("/reviewer") != 3 {
		t.Fatal(row, run, err)
	}
	if next, err := f.db.PendingDesignTurn(f.ctx); err != nil || next != nil {
		t.Fatal(next, err)
	}
}

func TestDesignReviewStops(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "revision", "goal", "failure", "unavailable", "budget", "stop", "restart", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			proposal := &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1}
			if mode == "missing" {
				proposal = nil
			}
			if mode == "revision" {
				proposal.Revision = 2
			}
			if mode == "goal" {
				proposal.Goal = "other"
			}
			turn := queueDesignReview(t, f, 0, proposal)
			if mode == "restart" {
				checkReviewRestart(t, f, turn)
				return
			}
			if mode == "budget" {
				f.e.deps.Limits.MaxTotalTokens = 1
			}
			entered := make(chan struct{}, 1)
			f.provider.set("/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				switch mode {
				case "stop":
					entered <- struct{}{}
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				case "failure":
					return codex.Response{}, errors.New("reviewer failed")
				case "unavailable":
					return codex.Response{}, codex.ErrProviderUnavailable
				case "rejected":
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}
				default:
					return passReview(), nil
				}
			})
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			if mode == "stop" {
				awaitSignal(t, entered)
				if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				if err := f.e.stopDesigner(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			finishDesigner(t, f)
			checkReviewFailure(t, f, turn, mode)
		})
	}
}

func checkReviewFailure(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	row := readDesignTurn(t, f, turn)
	expected := map[string]string{
		"missing":     "리뷰할 초안 r1이 지금 초안과 달라 리뷰하지 않았습니다.",
		"revision":    "리뷰할 초안 r2이 지금 초안과 달라 리뷰하지 않았습니다.",
		"goal":        "리뷰할 초안 r1이 지금 초안과 달라 리뷰하지 않았습니다.",
		"failure":     "리뷰어가 답하지 못했습니다 (internal_error).",
		"unavailable": "리뷰어가 답하지 못했습니다 (provider_unavailable).",
		"rejected":    "리뷰어가 답하지 못했습니다 (provider_rejected).",
		"budget":      "리뷰가 한도를 넘어 끊겼습니다. 다시 등록을 요청하면 리뷰를 새로 합니다.",
		"stop":        store.DesignTurnStopped,
	}[mode]
	if row.Error != expected || row.Answer != "" {
		t.Fatal(mode, row)
	}
	chat, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || len(turns) != 2 || chat.GoalID != "" || chat.Pending {
		t.Fatal(chat, turns, err)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	status := "failed"
	if mode == "stop" {
		status = "interrupted"
	}
	if err != nil || run.Status != status {
		t.Fatal(run, err)
	}
	if mode == "missing" || mode == "revision" || mode == "goal" {
		if f.provider.count("/reviewer") != 0 {
			t.Fatal("invalid proposal reached reviewer")
		}
	}
	if mode == "rejected" {
		checkDesignReviewAuth(t, f, run)
	}
}

func checkDesignReviewAuth(t *testing.T, f *fixture, run store.Run) {
	if !f.e.authPaused || f.e.authStage != "design_review" || f.e.authRole().Model != "reviewer" {
		t.Fatal("wrong auth role")
	}
	// Also exercise agent-level rejection's configured provider selection.
	f.e.providerMu.Lock()
	f.e.authPaused = false
	f.e.deps.Roles.Reviewer.Provider = "review-auth"
	f.e.pauseAuth("design", run.ID+1, "design_review", errors.New("rejection"))
	provider := f.e.authProvider
	f.e.providerMu.Unlock()
	if provider != "review-auth" {
		t.Fatal(provider)
	}
}

func TestDesignReviewLateReply(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	entered, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.provider.set("/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-release:
			return designReviewResponse(), nil
		}
	})
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// Let submit arrive before Tick cancels the job. The conditional answer must
	// lose to the stored stop even though the reviewer has returned findings.
	release <- struct{}{}
	finishDesigner(t, f)
	checkReviewFailure(t, f, turn, "stop")
}

func TestDesignReviewResultDuringCleanup(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint(restart), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
			entered, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			f.e.deps.Git = designTreeGit{Git: f.git, entered: entered, release: release}
			f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, entered)
			run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
			if err != nil || run.Status != "running" || run.Usage.Input != 5 {
				t.Fatal(run, err)
			}
			var result designReviewResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.Review == nil || result.Review.Verdict != "changes_requested" {
				t.Fatal(result, err)
			}
			checkDesignReviewChanges(t, f, turn)
			if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); !errors.Is(err, store.ErrDesignTurnNotPending) {
				t.Fatal("reply must win stop", err)
			}
			if restart {
				reopenDesignProposal(t, f, release)
				after, err := f.db.LastRun(f.ctx, designRef(), "design_review")
				if err != nil || after.Status != "interrupted" || after.Result != run.Result || after.Usage != run.Usage {
					t.Fatal(after, err)
				}
				checkDesignReviewChanges(t, f, turn)
			} else {
				release <- struct{}{}
				finishDesigner(t, f)
			}
		})
	}
}

func checkReviewRestart(t *testing.T, f *fixture, turn store.DesignTurn) {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDesignTurnRun(f.ctx, turn.ID, id); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	if err := f.e.resetDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatal(run, err)
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
	run, err = f.db.LastRun(f.ctx, designRef(), "design_review")
	row := readDesignTurn(t, f, turn)
	if err != nil || run.ID == id || run.Round != 2 || run.Status != "succeeded" || row.Answer != "설계 리뷰 r1: PASS. Verified diff\n\n엔진에 등록 기능이 없어 등록하지 않았습니다." || row.RunID != run.ID {
		t.Fatal(run, row, err)
	}
}
