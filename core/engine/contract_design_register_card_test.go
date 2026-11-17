package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseDesignRegisterCard(t *testing.T) {
	for _, mode := range []string{"normal", "unsupported", "register", "steered", "reset", "reset stopped", "reset waiting"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDesignRegisterCard(t, mode) }))
	}
}

func queueRegisterCardReview(t *testing.T, f *fixture, accepts bool, action string) store.DesignTurn {
	chat, id, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "초안을 검토해 주세요", AcceptsChoices: accepts, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	request := readDesignTurn(t, f, store.DesignTurn{ChatID: chat, ID: id})
	return queueDesignReviewInput(t, f, request, &agent.DraftAction{Action: action, Goal: "draft", Revision: 1})
}

func checkDesignRegisterCard(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	action := "review"
	if mode == "register" {
		action = mode
	}
	turn := queueRegisterCardReview(t, f, mode != "unsupported", action)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	if strings.HasPrefix(mode, "reset") {
		resetRegisterCardReview(t, f, turn, mode)
	} else if mode == "steered" {
		finishRegisterCardWithWaitingInput(t, f, turn)
	} else {
		designOK(t, f.e.startDesigner(f.ctx))
		finishDesigner(t, f)
	}
	want := mode == "normal" || mode == "reset"
	checkRegisterCardPending(t, f, turn, want)
	row := readDesignTurn(t, f, turn)
	if mode == "steered" {
		if row.Answer != "" || row.Notice != store.DesignSteeredText {
			t.Fatal("waiting human input did not supersede review", row)
		}
		return
	}
	if mode == "register" {
		requireText(t, row.Notice, "Goal draft를 등록했습니다")
		return
	}
	requireText(t, row.Answer, "설계 검토 r1: PASS. Verified diff")
	if row.Notice != designReadyNotice(1) || row.Error != "" {
		t.Fatal("PASS notice was lost", row)
	}
	checkDesignReviewUnregistered(t, f, turn.ChatID)
	if mode == "normal" || mode == "unsupported" || mode == "reset" {
		checkDesignPassOnly(t, f, turn, 1)
	}
	if mode == "reset" {
		checkRecoveredRegisterCardAnswer(t, f, turn)
	}
}

func resetRegisterCardReview(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	storeDesignTableRound(t, f, turn, designReviewResult{Goal: "draft", Revision: 1, Review: &agent.Review{Verdict: "pass", Summary: "Verified diff"}}, false)
	if mode == "reset stopped" {
		designOK(t, f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()))
	}
	if mode == "reset waiting" {
		_, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{RequestID: "waiting", Text: "다른 일을 먼저", Mode: "queue"}, f.clock.Now())
		designOK(t, err)
	}
	f.e = New(f.deps)
	designOK(t, f.e.resetDesigner(f.ctx))
}

func checkRecoveredRegisterCardAnswer(t *testing.T, f *fixture, turn store.DesignTurn) {
	before, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	designOK(t, f.e.resetDesigner(f.ctx))
	after, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	if briefJSON(before) != briefJSON(after) || f.provider.requestCount() != 0 {
		t.Fatal("second reset duplicated or executed the card", before, after)
	}
	answer, err := f.db.AnswerDesignChoice(f.ctx, turn.ChatID, turn.ID, []store.DesignAnswer{{OptionID: "go"}}, store.DesignTurnInput{RequestID: "register"}, f.clock.Now())
	designOK(t, err)
	if answer.Delivery != "done" || answer.RunID != 0 {
		t.Fatal("recovered card required a model", answer)
	}
	_, err = f.db.Goal(f.ctx, "draft")
	designOK(t, err)
}

// Complete the real review work first, then admit the input before the terminal writer.
func finishRegisterCardWithWaitingInput(t *testing.T, f *fixture, turn store.DesignTurn) {
	a, err := f.e.openDesignTurn(f.ctx, turn)
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, a.runID, f.clock.Now())
	designOK(t, err)
	meta, err := f.e.runDesignWork(f.ctx, a, turn)
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, a.runID, a.result))
	_, err = f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{RequestID: "waiting", Text: "추가 지시", Mode: "queue"}, f.clock.Now())
	designOK(t, err)
	err = f.e.finishDesignTurn(f.ctx, turn, a.runID, a.result, meta, nil)
	if !errors.Is(err, store.ErrDesignSteered) {
		t.Fatalf("finish review = %v; want steered", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
}

func checkRegisterCardPending(t *testing.T, f *fixture, turn store.DesignTurn, want bool) {
	row := readDesignTurn(t, f, turn)
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	designOK(t, err)
	if !want {
		if row.Decision != nil || chat.PendingChoiceID != 0 {
			t.Fatal("unexpected registration card", row, chat)
		}
		return
	}
	card, err := agent.ParseDesignChoice(row.Decision)
	designOK(t, err)
	if card.Kind != "register" || len(card.Questions) != 1 || !strings.Contains(card.Questions[0].Title, "draft") || card.Questions[0].Options[0].ID != "go" || card.Questions[0].Options[1].ID != "later" || chat.PendingChoiceID != turn.ID {
		t.Fatal("missing review registration card", card, chat)
	}
}

func caseAssistantRegisterCard(t *testing.T) {
	for _, mode := range []string{"fresh", "continued", "later"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkAssistantRegisterCard(t, mode) }))
	}
}

func checkAssistantRegisterCard(t *testing.T, mode string) {
	f, chat := newAssistantFixture(t)
	input, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{RequestID: "draft", Text: "초안을 검토해 주세요", AcceptsChoices: true, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		r := response(toolCall("reply", map[string]any{"text": "초안 검토", "draft_action": &agent.DraftAction{Action: "review", Goal: "draft", Revision: 1}}))
		if n == 0 {
			r = response(toolCall("save_draft", map[string]any{"design": "결과와 확인 방법", "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		if mode == "fresh" {
			r.CacheTTL = "5m"
		}
		return r, nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	next, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(next) != 1 || next[0].Kind != "review" {
		t.Fatal(next, readDesignTurn(t, f, input.DesignTurn))
	}
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	turn := next[0]
	checkRegisterCardPending(t, f, turn, true)
	if mode == "fresh" {
		f.clock.advance(6 * time.Minute)
	}
	option := "go"
	if mode == "later" {
		option = "later"
	}
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, turn.ID, []store.DesignAnswer{{OptionID: option, Text: "등록 뒤의 질문입니다"}}, store.DesignTurnInput{RequestID: "answer", AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
	requests := make(chan codex.Request, 2)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "덧붙인 글에 답했습니다"), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	message := req.Items[len(req.Items)-1].Text
	requireText(t, message, "덧붙인 글: 등록 뒤의 질문입니다")
	registered := "이 답으로 Goal을 이미 등록했다. 다시 등록하지 않는다."
	if strings.Contains(message, registered) != (option == "go") {
		t.Fatal("registration status not conveyed in current message", message)
	}
	if mode == "fresh" && len(req.Items) != 1 || mode != "fresh" && len(req.Items) <= 1 {
		t.Fatal("wrong fresh/continued path", mode, len(req.Items))
	}
	if row := readDesignTurn(t, f, answer.DesignTurn); row.Error != "" || row.Answer != "덧붙인 글에 답했습니다" {
		t.Fatal(row)
	}
	plain, err := f.db.AcceptDesignTurn(f.ctx, chat, store.DesignTurnInput{RequestID: "plain", Text: "일반 입력 원문\n둘째 줄"}, f.clock.Now())
	designOK(t, err)
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	req = awaitSignal(t, f.waitCtx, requests)
	_, message, _ = strings.Cut(req.Items[len(req.Items)-1].Text, "\n## Message\n")
	message, _, _ = strings.Cut(message, "\n\n## Finish")
	if strings.TrimSuffix(message, "\n") != plain.Text {
		t.Fatal("plain message changed", message)
	}
}
