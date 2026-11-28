package engine

import (
	"context"
	"encoding/json"
	"fmt"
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

	t.Run("first and decreasing", func(t *testing.T) { synctest.Test(t, bubbleDesignReviewDecreasing) })
	t.Run("stalled", checkDesignReviewStalledCases)
	t.Run("no false stall", checkDesignReviewNoFalseStall)
	t.Run("resume after stall", checkDesignReviewResumeAfterStall)
}

func bubbleDesignReviewDecreasing(t *testing.T) {
	f := newDesignFixture(t, nil)
	queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	packets := make(chan string, 2)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		packets <- req.Items[0].Text
		if n == 0 {
			return changesReview("r1", 3, 1, nil), nil
		}
		return changesReview("r2", 1, 0, []agent.PriorFinding{
			{Finding: 1, Resolved: true, Reason: "구조 주인에서 해결"},
			{Finding: 2, Resolved: true, Reason: "함께 해결"},
			{Finding: 3, Resolved: false, Reason: "증상만 막음: Task 2 남음"},
			{Finding: 4, Resolved: true, Reason: "반영"},
		}), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	<-packets
	firstRun, firstRes := lastDesignReviewResult(t, f)
	if firstRes.Stalled || firstRes.PrevBlocking != 0 || firstRes.Blocking != 3 {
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
	if secondRes.Stalled || secondRes.PrevBlocking != 3 || secondRes.Blocking != 1 {
		t.Fatalf("decreasing review result = %+v", secondRes)
	}
	row := readDesignTurn(t, f, secondTurn)
	if row.Error != "" || row.Notice != "" {
		t.Fatalf("decreasing review unexpected notice/error: %+v", row)
	}
	_ = pendingDesignTurn(t, f, "revise")
}

func checkDesignReviewStalledCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		first  int
		second int
	}{
		{"equal", 2, 2},
		{"increased", 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newDesignFixture(t, nil)
				chat, stalledTurn := runStalledReviewCycle(t, f, tc.first, tc.second)
				_, res := lastDesignReviewResult(t, f)
				if !res.Stalled || res.PrevBlocking != tc.first || res.Blocking != tc.second {
					t.Fatalf("stalled result = %+v", res)
				}
				pending, err := f.db.PendingDesignTurns(f.ctx)
				designOK(t, err)
				if len(pending) != 0 {
					t.Fatalf("stalled review created follow-up turn: %+v", pending)
				}
				row := readDesignTurn(t, f, stalledTurn)
				wantNotice := fmt.Sprintf("r2 설계 검토에서 blocking 지적이 줄지 않아(%d → %d) 자동 수정을 멈췄습니다. 방향을 정해 메시지를 보내면 이어서 진행합니다.", tc.first, tc.second)
				if row.Error != "" || row.Notice != wantNotice || !strings.Contains(row.DisplayAnswer(), wantNotice) {
					t.Fatalf("stalled turn = %+v", row)
				}
				state, err := f.db.DesignInputState(f.ctx, chat)
				designOK(t, err)
				if state.QueuePaused {
					t.Fatal("stalled review paused chat queue")
				}
			})
		})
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
				priorTurn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
				prevReview := &agent.Review{Verdict: tc.verdict, Summary: "prev"}
				if tc.verdict == "changes_requested" {
					prevReview.Findings = blockingFindings("prev", 1)
				}
				prevRun, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
				designOK(t, err)
				_, err = f.db.ClaimDesignQueue(f.ctx, priorTurn.ChatID, priorTurn.ID, 0, prevRun, f.clock.Now())
				designOK(t, err)
				prevVal := designReviewResult{Draft: tc.prevDraft, Revision: 1, Reused: tc.reused, Review: prevReview}
				designOK(t, f.db.SetDesignRunResult(f.ctx, prevRun, prevVal))
				designOK(t, f.db.AnswerDesignTurnThen(f.ctx, priorTurn.ID, prevRun, "stored review", store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "revise", Text: "# Review findings\nprev"}))
				designOK(t, f.db.FinishRun(f.ctx, prevRun, "succeeded", "", briefJSON(prevVal), f.clock.Now()))

				runAutoRevise(t, f, "D-1", 2, "review")
				reviewTurn := pendingDesignTurn(t, f, "review")
				f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return changesReview("r2", 2, 0, nil), nil
				})
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				_, res := lastDesignReviewResult(t, f)
				if res.Stalled || res.PrevBlocking != 0 || res.Blocking != 2 {
					t.Fatalf("%s wrongly stalled: %+v", tc.name, res)
				}
				row := readDesignTurn(t, f, reviewTurn)
				if row.Error != "" || row.Notice != "" {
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
				chat, _ := runStalledReviewCycle(t, f, 2, 2)
				if mode == "message" {
					queueDesign(t, f, chat, "소유권을 단일 컴포넌트로 합쳐서 다시 설계해 주세요")
				} else {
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
				runAutoRevise(t, f, "D-1", 3, "review")
				resumedTurn := pendingDesignTurn(t, f, "review")
				packets := make(chan string, 2)
				step := 0
				f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					step++
					packets <- req.Items[0].Text
					return changesReview(fmt.Sprintf("r%d", 2+step), 2, 0, []agent.PriorFinding{
						{Finding: 1, Resolved: false, Reason: "증상만 막음"},
						{Finding: 2, Resolved: false, Reason: "남은 자리"},
					}), nil
				})
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				resumedPacket := <-packets
				requireText(t, resumedPacket, "# Prior findings", "r2 blocking 1", "Prior findings and dispositions", "증상만 막음")
				_, resumedRes := lastDesignReviewResult(t, f)
				if resumedRes.Stalled || resumedRes.PrevBlocking != 0 || resumedRes.Blocking != 2 {
					t.Fatalf("resumed review must start a fresh segment: %+v", resumedRes)
				}
				if row := readDesignTurn(t, f, resumedTurn); row.Error != "" || row.Notice != "" {
					t.Fatalf("resumed review unexpected notice/error: %+v", row)
				}
				_ = pendingDesignTurn(t, f, "revise")

				// A subsequent non-converging automatic revise in the new segment stalls again.
				runAutoRevise(t, f, "D-1", 4, "review")
				fourthTurn := pendingDesignTurn(t, f, "review")
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
				<-packets
				_, fourthRes := lastDesignReviewResult(t, f)
				if !fourthRes.Stalled || fourthRes.PrevBlocking != 2 || fourthRes.Blocking != 2 {
					t.Fatalf("second segment did not stall: %+v", fourthRes)
				}
				row := readDesignTurn(t, f, fourthTurn)
				requireText(t, row.Notice, "r4 설계 검토에서 blocking 지적이 줄지 않아(2 → 2)")
			})
		})
	}
}

func runStalledReviewCycle(t *testing.T, f *fixture, firstBlocking, secondBlocking int) (int64, store.DesignTurn) {
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return changesReview("r1", firstBlocking, 0, nil), nil
		}
		prior := make([]agent.PriorFinding, firstBlocking)
		for i := range prior {
			prior[i] = agent.PriorFinding{Finding: i + 1, Resolved: false, Reason: "증상만 막음"}
		}
		return changesReview("r2", secondBlocking, 0, prior), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	runAutoRevise(t, f, "D-1", 2, "review")
	secondTurn := pendingDesignTurn(t, f, "review")
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return turn.ChatID, secondTurn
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
	if prior == nil {
		prior = []agent.PriorFinding{}
	}
	nextFinding := 0
	for _, p := range prior {
		if !p.Resolved && nextFinding < len(findings) {
			findings[nextFinding].Reraises = p.Finding
			nextFinding++
		}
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
