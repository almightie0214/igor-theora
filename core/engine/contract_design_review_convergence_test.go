package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignReviewConvergence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("new finding continues", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewNewFinding) })
	t.Run("stalled after two consecutive reraises", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewRepeatedChain) })
	t.Run("decreasing count still stalls", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewDecreasingStall) })
	t.Run("human middle review does not stall", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewHumanMiddle) })
	t.Run("minor start does not stall until blocking chain", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewMinorStart) })
	t.Run("no false stall", checkDesignReviewNoFalseStall)
	t.Run("resume after stall", checkDesignReviewResumeAfterStall)
}

func bubbleDesignReviewNewFinding(t *testing.T) {
	f := newDesignFixture(t, nil)
	queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	packets := make(chan string, 2)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		packets <- req.Items[0].Text
		if n == 0 {
			return changesReview("r1", 1, 0, nil), nil
		}
		return changesReview("r2", 1, 0, []agent.PriorFinding{
			{Finding: 1, Resolved: true, Reason: "구조 주인에서 해결"},
		}), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	<-packets
	firstRun, firstRes := lastDesignReviewResult(t, f)
	if firstRes.Stalled || len(firstRes.StalledChains) != 0 {
		t.Fatalf("first review result = %+v", firstRes)
	}
	revise := pendingDesignTurn(t, f, "revise")
	checkRevisePromptFormat(t, revise.Text, "review", 1, firstRun.ID)

	runAutoRevise(t, f, "D-1", 2, "review")
	secondTurn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	secondPacket := <-packets
	requireText(t, secondPacket, "# Prior findings", "r1 blocking 1", "Prior findings and dispositions", "증상만 막음")
	_, secondRes := lastDesignReviewResult(t, f)
	if secondRes.Stalled || len(secondRes.StalledChains) != 0 {
		t.Fatalf("new finding review wrongly stalled: %+v", secondRes)
	}
	if row := readDesignTurn(t, f, secondTurn); row.Error != "" || row.Notice != "" {
		t.Fatalf("new finding review unexpected notice/error: %+v", row)
	}
	_ = pendingDesignTurn(t, f, "revise")
}

func bubbleDesignReviewRepeatedChain(t *testing.T) {
	f := newDesignFixture(t, nil)
	chat, r2Turn, r3Turn := runStalledReviewCycle(t, f)
	if row := readDesignTurn(t, f, r2Turn); row.Error != "" || row.Notice != "" {
		t.Fatalf("single reraise review unexpected notice/error: %+v", row)
	}
	_, res := lastDesignReviewResult(t, f)
	wantChains := []string{"r1-1 → r2-1 → r3-1"}
	if !res.Stalled || !slices.Equal(res.StalledChains, wantChains) {
		t.Fatalf("stalled result = %+v; want chains %v", res, wantChains)
	}
	pending, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatalf("stalled review created follow-up turn: %+v", pending)
	}
	row := readDesignTurn(t, f, r3Turn)
	wantNotice := "r3 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(r1-1 → r2-1 → r3-1) 자동 수정을 멈췄습니다. 방향을 정해 메시지를 보내면 이어서 진행합니다."
	if row.Error != "" || row.Notice != wantNotice || !strings.Contains(row.DisplayAnswer(), wantNotice) {
		t.Fatalf("stalled turn = %+v", row)
	}
	state, err := f.db.DesignInputState(f.ctx, chat)
	designOK(t, err)
	if state.QueuePaused {
		t.Fatal("stalled review paused chat queue")
	}
}

func bubbleDesignReviewDecreasingStall(t *testing.T) {
	f := newDesignFixture(t, nil)
	queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return changesReview("r1", 3, 0, nil), nil
		case 1:
			return changesReview("r2", 2, 0, []agent.PriorFinding{
				{Finding: 1, Resolved: true, Reason: "해결"},
				{Finding: 2, Resolved: false, Reason: "남음"},
				{Finding: 3, Resolved: false, Reason: "남음"},
			}), nil
		default:
			return changesReview("r3", 1, 0, []agent.PriorFinding{
				{Finding: 1, Resolved: true, Reason: "해결"},
				{Finding: 2, Resolved: false, Reason: "여전히 남음"},
			}), nil
		}
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	runAutoRevise(t, f, "D-1", 2, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r2Res := lastDesignReviewResult(t, f)
	if r2Res.Stalled || len(r2Res.StalledChains) != 0 {
		t.Fatalf("r2 wrongly stalled: %+v", r2Res)
	}
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 3, "review")
	r3Turn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r3Res := lastDesignReviewResult(t, f)
	wantChains := []string{"r1-3 → r2-2 → r3-1"}
	if !r3Res.Stalled || !slices.Equal(r3Res.StalledChains, wantChains) {
		t.Fatalf("decreasing chain result = %+v; want %v", r3Res, wantChains)
	}
	row := readDesignTurn(t, f, r3Turn)
	requireText(t, row.Notice, "r3 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(r1-3 → r2-2 → r3-1)")
	pending, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatalf("stalled decreasing review left pending turns: %+v", pending)
	}
}

func bubbleDesignReviewHumanMiddle(t *testing.T) {
	f := newDesignFixture(t, nil)
	firstTurn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		tag := fmt.Sprintf("r%d", n+1)
		if n == 0 {
			return changesReview(tag, 1, 0, nil), nil
		}
		return changesReview(tag, 1, 0, []agent.PriorFinding{{Finding: 1, Resolved: false, Reason: "미해결"}}), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_ = pendingDesignTurn(t, f, "revise")

	// Auto-revise replies without a draft proposal, then the human resumes with a message.
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "사람 방향을 기다립니다"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)

	queueDesign(t, f, firstTurn.ChatID, "이 방향으로 다시 검토해 주세요")
	runAutoRevise(t, f, "D-1", 2, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r2Res := lastDesignReviewResult(t, f)
	if r2Res.Stalled {
		t.Fatalf("human-triggered r2 wrongly stalled: %+v", r2Res)
	}
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 3, "review")
	r3Turn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r3Res := lastDesignReviewResult(t, f)
	if r3Res.Stalled || len(r3Res.StalledChains) != 0 {
		t.Fatalf("r3 after human-triggered r2 wrongly stalled: %+v", r3Res)
	}
	if row := readDesignTurn(t, f, r3Turn); row.Error != "" || row.Notice != "" {
		t.Fatalf("r3 unexpected notice/error: %+v", row)
	}
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 4, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r4Res := lastDesignReviewResult(t, f)
	wantChains := []string{"r2-1 → r3-1 → r4-1"}
	if !r4Res.Stalled || !slices.Equal(r4Res.StalledChains, wantChains) {
		t.Fatalf("r4 did not stall from human-triggered r2: %+v", r4Res)
	}
}

func bubbleDesignReviewMinorStart(t *testing.T) {
	f := newDesignFixture(t, nil)
	queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return changesReview("r1", 1, 1, nil), nil
		case 1:
			findings := blockingFindings("r2", 2)
			findings[1].Reraises = 2
			return reviewResponse("r2", findings, []agent.PriorFinding{
				{Finding: 1, Resolved: true, Reason: "해결"},
				{Finding: 2, Resolved: false, Reason: "blocking으로 격상"},
			}), nil
		case 2:
			findings := blockingFindings("r3", 1)
			findings[0].Reraises = 2
			return reviewResponse("r3", findings, []agent.PriorFinding{
				{Finding: 1, Resolved: true, Reason: "해결"},
				{Finding: 2, Resolved: false, Reason: "미해결"},
			}), nil
		default:
			findings := blockingFindings("r4", 1)
			findings[0].Reraises = 1
			return reviewResponse("r4", findings, []agent.PriorFinding{
				{Finding: 1, Resolved: false, Reason: "두 판 연달아 미해결"},
			}), nil
		}
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	runAutoRevise(t, f, "D-1", 2, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 3, "review")
	r3Turn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r3Res := lastDesignReviewResult(t, f)
	if r3Res.Stalled || len(r3Res.StalledChains) != 0 {
		t.Fatalf("minor-started chain wrongly stalled at r3: %+v", r3Res)
	}
	if row := readDesignTurn(t, f, r3Turn); row.Error != "" || row.Notice != "" {
		t.Fatalf("r3 unexpected notice/error: %+v", row)
	}
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 4, "review")
	r4Turn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, r4Res := lastDesignReviewResult(t, f)
	wantChains := []string{"r2-2 → r3-1 → r4-1"}
	if !r4Res.Stalled || !slices.Equal(r4Res.StalledChains, wantChains) {
		t.Fatalf("r4 result = %+v; want %v", r4Res, wantChains)
	}
	row := readDesignTurn(t, f, r4Turn)
	requireText(t, row.Notice, "r4 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(r2-2 → r3-1 → r4-1)")
	pending, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatalf("stalled r4 left pending turns: %+v", pending)
	}
}

func checkDesignReviewNoFalseStall(t *testing.T) {
	for _, tc := range []struct {
		name      string
		prevDraft string
		verdict   string
		reused    int64
	}{
		{"other_draft", "D-2", "changes_requested", 0},
		{"prior_pass", "D-1", "pass", 0},
		{"reused_prior", "D-1", "changes_requested", 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDesignFixture(t, nil)
				r1Turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
				r1Val := designReviewResult{
					Draft:    tc.prevDraft,
					Revision: 1,
					Reused:   tc.reused,
					Review:   &agent.Review{Verdict: tc.verdict, Summary: "r1", Findings: blockingFindings("r1", 1)},
				}
				seedStoredDesignReview(t, f, r1Turn, r1Val)

				runAutoRevise(t, f, "D-1", 2, "review")
				r2Turn := pendingDesignTurn(t, f, "review")
				r2Findings := blockingFindings("r2", 1)
				r2Findings[0].Reraises = 1
				r2Val := designReviewResult{
					Draft:    "D-1",
					Revision: 2,
					Review:   &agent.Review{Verdict: "changes_requested", Summary: "r2", Findings: r2Findings},
				}
				seedStoredDesignReview(t, f, r2Turn, r2Val)

				runAutoRevise(t, f, "D-1", 3, "review")
				r3Turn := pendingDesignTurn(t, f, "review")
				f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return changesReview("r3", 1, 0, []agent.PriorFinding{{Finding: 1, Resolved: false, Reason: "남음"}}), nil
				})
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				_, res := lastDesignReviewResult(t, f)
				if res.Stalled || len(res.StalledChains) != 0 {
					t.Fatalf("%s wrongly stalled: %+v", tc.name, res)
				}
				if row := readDesignTurn(t, f, r3Turn); row.Error != "" || row.Notice != "" {
					t.Fatalf("%s unexpected turn notice/error: %+v", tc.name, row)
				}
				_ = pendingDesignTurn(t, f, "revise")
			})
		})
	}
}

func checkDesignReviewResumeAfterStall(t *testing.T) {
	for _, mode := range []string{"message", "decision_answer"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDesignFixture(t, nil)
				chat, _, _ := runStalledReviewCycle(t, f)
				queueDesignResumeInput(t, f, chat, mode)

				packets := make(chan string, 3)
				step := 0
				f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					step++
					packets <- req.Items[0].Text
					return changesReview(fmt.Sprintf("r%d", 3+step), 1, 0, []agent.PriorFinding{
						{Finding: 1, Resolved: false, Reason: "증상만 막음"},
					}), nil
				})
				runAutoRevise(t, f, "D-1", 4, "review")
				r4Turn := pendingDesignTurn(t, f, "review")
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				requireText(t, <-packets, "# Prior findings", "r3 blocking 1", "Prior findings and dispositions", "증상만 막음")
				_, r4Res := lastDesignReviewResult(t, f)
				if r4Res.Stalled || len(r4Res.StalledChains) != 0 {
					t.Fatalf("resumed r4 must start a fresh segment: %+v", r4Res)
				}
				if row := readDesignTurn(t, f, r4Turn); row.Error != "" || row.Notice != "" {
					t.Fatalf("resumed r4 unexpected notice/error: %+v", row)
				}
				_ = pendingDesignTurn(t, f, "revise")

				runAutoRevise(t, f, "D-1", 5, "review")
				r5Turn := pendingDesignTurn(t, f, "review")
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				<-packets
				_, r5Res := lastDesignReviewResult(t, f)
				if r5Res.Stalled || len(r5Res.StalledChains) != 0 {
					t.Fatalf("first auto-revise r5 in resumed segment wrongly stalled: %+v", r5Res)
				}
				if row := readDesignTurn(t, f, r5Turn); row.Error != "" || row.Notice != "" {
					t.Fatalf("r5 unexpected notice/error: %+v", row)
				}
				_ = pendingDesignTurn(t, f, "revise")

				runAutoRevise(t, f, "D-1", 6, "review")
				r6Turn := pendingDesignTurn(t, f, "review")
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				<-packets
				_, r6Res := lastDesignReviewResult(t, f)
				wantChains := []string{"r4-1 → r5-1 → r6-1"}
				if !r6Res.Stalled || !slices.Equal(r6Res.StalledChains, wantChains) {
					t.Fatalf("second segment did not stall at r6: %+v", r6Res)
				}
				row := readDesignTurn(t, f, r6Turn)
				requireText(t, row.Notice, "r6 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(r4-1 → r5-1 → r6-1)")
			})
		})
	}
}

func seedStoredDesignReview(t *testing.T, f *fixture, turn store.DesignTurn, value designReviewResult) {
	t.Helper()
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, run, f.clock.Now())
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, value))
	designOK(t, f.db.AnswerDesignTurnThen(f.ctx, turn.ID, run, "stored review", store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "revise", Text: "# Review findings\nprev"}))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(value), f.clock.Now()))
}

func queueDesignResumeInput(t *testing.T, f *fixture, chat int64, mode string) {
	t.Helper()
	if mode == "message" {
		queueDesign(t, f, chat, "소유권을 단일 컴포넌트로 합쳐서 다시 설계해 주세요")
		return
	}
	_, askID, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "어떻게 수정할까요", AcceptsChoices: true, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	card := []byte(`{"kind":"revise","questions":[{"title":"구조를 통합해 초안을 수정할까요?","options":[{"id":"go","label":"수정"},{"id":"later","label":"아직"}],"recommended":"go"}]}`)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, askID, run, "단일 주인 구조로 고치겠습니다.", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
	_, err = f.db.AnswerDesignChoice(f.ctx, chat, askID, []store.DesignAnswer{{OptionID: "go"}}, store.DesignTurnInput{RequestID: "resume-choice", AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
}

func runStalledReviewCycle(t *testing.T, f *fixture) (int64, store.DesignTurn, store.DesignTurn) {
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		tag := fmt.Sprintf("r%d", n+1)
		if n == 0 {
			return changesReview(tag, 1, 0, nil), nil
		}
		return changesReview(tag, 1, 0, []agent.PriorFinding{{Finding: 1, Resolved: false, Reason: "증상만 막음"}}), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	runAutoRevise(t, f, "D-1", 2, "review")
	secondTurn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	_, secondRes := lastDesignReviewResult(t, f)
	if secondRes.Stalled || len(secondRes.StalledChains) != 0 {
		t.Fatalf("r2 wrongly stalled after single reraise: %+v", secondRes)
	}
	_ = pendingDesignTurn(t, f, "revise")

	runAutoRevise(t, f, "D-1", 3, "review")
	thirdTurn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return turn.ChatID, secondTurn, thirdTurn
}

func runAutoRevise(t *testing.T, f *fixture, draft string, revision int64, action string) {
	saved := false
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if !saved {
			saved = true
			card := draftGoal("draft")
			return response(toolCall("save_draft", map[string]any{
				"id":     draft,
				"design": fmt.Sprintf("# 수정 r%d\nwidth: tasks 1 chain 1 start 1 review-deps 0\n", revision),
				"goal":   card,
			})), nil
		}
		return response(toolCall("reply", map[string]any{
			"text":         fmt.Sprintf("공통 원인 수정 r%d", revision),
			"draft_action": &agent.DraftAction{Action: action, Draft: draft, Revision: revision},
		})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
}

func reviewResponse(tag string, findings []agent.Finding, prior []agent.PriorFinding) codex.Response {
	if prior == nil {
		prior = []agent.PriorFinding{}
	}
	r := response(toolCall("submit_review", agent.Review{
		Verdict:  "changes_requested",
		Summary:  tag + " changes requested",
		Findings: findings,
		Prior:    prior,
	}))
	r.Provider, r.Model = "codex", "reviewer"
	return r
}

func changesReview(tag string, blocking, minor int, prior []agent.PriorFinding) codex.Response {
	findings := blockingFindings(tag, blocking)
	for i := range minor {
		findings = append(findings, agent.Finding{
			Severity: "minor",
			File:     "design.md",
			Summary:  fmt.Sprintf("%s minor %d", tag, i+1),
			Reason:   "minor detail",
		})
	}
	nextFinding := 0
	for _, p := range prior {
		if !p.Resolved && nextFinding < len(findings) {
			findings[nextFinding].Reraises = p.Finding
			nextFinding++
		}
	}
	return reviewResponse(tag, findings, prior)
}

func blockingFindings(tag string, count int) []agent.Finding {
	findings := make([]agent.Finding, count)
	for i := range count {
		findings[i] = agent.Finding{
			Severity: "blocking",
			File:     "design.md",
			Line:     i + 1,
			Rule:     "공통 원인 규칙",
			Summary:  fmt.Sprintf("%s blocking %d", tag, i+1),
			Reason:   "구조 누락",
			Trigger:  "설계대로 구현",
		}
	}
	return findings
}

func lastDesignReviewResult(t *testing.T, f *fixture) (store.Run, designReviewResult) {
	t.Helper()
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	var value designReviewResult
	designOK(t, json.Unmarshal([]byte(run.Result), &value))
	return run, value
}

func pendingDesignTurn(t *testing.T, f *fixture, kind string) store.DesignTurn {
	t.Helper()
	turns, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(turns) != 1 || turns[0].Kind != kind {
		t.Fatalf("pending turns = %+v; want single %q", turns, kind)
	}
	return turns[0]
}

func checkRevisePromptFormat(t *testing.T, text, action string, revision, runID int64) {
	t.Helper()
	lines := strings.Split(text, "\n")
	if len(lines) < 4 {
		t.Fatalf("revise prompt too short: %q", text)
	}
	wantHead := []string{
		"# Review findings",
		fmt.Sprintf("반영한 판본은 draft_action %s으로 다시 제안한다.", action),
		fmt.Sprintf("설계 검토 r%d (run %d)의 지적을 반영한다.", revision, runID),
	}
	for i, want := range wantHead {
		if lines[i] != want {
			t.Fatalf("revise header line %d = %q; want %q", i+1, lines[i], want)
		}
	}
	requireText(t, lines[3], "공통 원인", "한 문장 찾기 기준", "title·spec·touches·allowed·deps·checks", "width", "주인 구조")
}
