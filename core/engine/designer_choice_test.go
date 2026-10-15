package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func designerChoice() *agent.DesignChoice {
	return &agent.DesignChoice{Title: "구현 방식을 선택하세요", Options: []agent.DesignChoiceOption{{ID: "a", Label: "첫째"}, {ID: "b", Label: "둘째"}}, Recommended: "a"}
}

// Seed a completed question for consumer-specific tests; producer tests below
// run real agent parsing and inspect the tools actually sent to the provider.
func finishChoice(t *testing.T, f *fixture, turn store.DesignTurn, value *agent.MaestroResult) {
	d := readDesignDelivery(t, f, turn)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", BaseCommit: f.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, d.EditVersion, run, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err = f.db.SetDesignRunResult(f.ctx, run, value, store.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err = f.e.finishDesignTurn(f.ctx, turn, run, value, store.DesignTurnMeta{}, nil); err != nil {
		t.Fatal(err)
	}
	if err = f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(value), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func newChoiceChat(t *testing.T, f *fixture) (store.DesignTurn, store.DesignTurn) {
	turn := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "選択前の依頼", AcceptsChoices: true})
	queued := waitingDesign(t, f, turn.ChatID, "まだ送っていない入力", nil)
	if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	finishChoice(t, f, turn, &agent.MaestroResult{Action: "reply", Text: "選択してください", Decision: designerChoice()})
	turn = readDesignTurn(t, f, turn)
	if len(turn.Decision) == 0 || turn.Answer == "" || turn.Error != "" {
		t.Fatal(turn)
	}
	return turn, queued
}

func TestDesignerChoiceNoDraftAction(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"register", "delete", "none"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			question, queued := newChoiceChat(t, f)
			before, _, err := f.db.DesignChat(f.ctx, question.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, "", store.DesignTurnInput{Text: "초안삭제 r1", RequestID: "choice-answer", AcceptsChoices: true}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				args := map[string]any{"text": "답을 반영했습니다"}
				if action != "none" {
					args["draft_action"] = &agent.DraftAction{Action: action, Revision: 1, Goal: "draft"}
				}
				return response(toolCall("reply", args)), nil
			})
			f.tick()
			finishDesigner(t, f)
			row := readDesignTurn(t, f, answer.DesignTurn)
			run, err := f.db.LastRun(f.ctx, designRef(), "design")
			if err != nil {
				t.Fatal(err)
			}
			if action == "none" {
				if row.Answer == "" || row.Error != "" || run.Status != "succeeded" {
					t.Fatal(row, run)
				}
			} else if row.Error == "" || row.Answer != "" || run.Status != "failed" {
				t.Fatal("answer became draft authority", row, run)
			}
			checkChoiceDraftState(t, f, before)
			checkChoiceQueue(t, f, queued)
		})
	}
}

func checkChoiceDraftState(t *testing.T, f *fixture, before store.DesignChat) {
	after, turns, err := f.db.DesignChat(f.ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || string(after.Draft) != string(before.Draft) || after.GoalID != "" || after.RegisteringRevision != nil || after.PendingChoiceID != 0 {
		t.Fatal(after, before)
	}
	for _, turn := range turns {
		if turn.Kind == "review" || turn.DraftAction != nil {
			t.Fatal("question answer created proposal or review", turn)
		}
	}
	goals, err := f.db.Goals(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, goal := range goals {
		if goal.ID == "draft" {
			t.Fatal("registered from answer", goal)
		}
	}
}

func checkChoiceQueue(t *testing.T, f *fixture, queued store.DesignTurn) {
	row := readDesignDelivery(t, f, queued)
	if row.RunID != 0 || row.Delivery != "queued" || row.Error != "" || row.Answer != "" || row.PreviousTurnID != nil {
		t.Fatal("queue changed before dispatch", row)
	}
}

func TestDesignerChoicePriority(t *testing.T) {
	t.Parallel()
	for _, fresh := range []bool{true, false} {
		t.Run(map[bool]string{true: "fresh", false: "continued"}[fresh], func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			question, queued := newChoiceChat(t, f)
			reopenDesignQueue(t, f)
			requests := queueRequests(t, f)
			f.tick()
			if f.provider.count("/designer") != 0 {
				t.Fatal("pending question occupied provider")
			}
			answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, "a", store.DesignTurnInput{RequestID: "answer", AcceptsChoices: true}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			if !fresh {
				designEvent(t, f, question.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "original"}}})
				designEvent(t, f, question.RunID, agent.ModelResponse, response(toolCall("reply", map[string]any{"text": question.Answer})))
				designEvent(t, f, question.RunID, agent.ToolResult, map[string]any{"call_id": "reply", "output": "ok"})
			}
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			last := req.Items[len(req.Items)-1].Text
			requireText(t, last, "option: a", "구현 방식을 선택하세요", "첫째")
			if strings.Contains(briefJSON(req.Items), queued.Text) {
				t.Fatal("queue leaked before answer", req.Items)
			}
			if fresh == strings.HasPrefix(last, "# Turn\n") {
				t.Fatal("wrong request path", last)
			}
			checkDesignPredecessor(t, f, answer.DesignTurn, question.ID)
			checkChoiceQueue(t, f, queued)
			f.tick()
			finishDesigner(t, f)
			readDesignRequest(t, requests)
			checkDesignPredecessor(t, f, queued, answer.ID)
		})
	}
}

func TestDesignerChoiceNextQuestion(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	question, queued := newChoiceChat(t, f)
	answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, "b", store.DesignTurnInput{RequestID: "first-answer", AcceptsChoices: true}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	finishChoice(t, f, answer.DesignTurn, &agent.MaestroResult{Action: "reply", Text: "次の質問", Decision: designerChoice()})
	reopenDesignQueue(t, f)
	c, _, err := f.db.DesignChat(f.ctx, question.ChatID)
	if err != nil || c.PendingChoiceID != answer.ID {
		t.Fatal(c, err)
	}
	f.tick()
	if f.provider.count("/designer") != 0 {
		t.Fatal("queue ran past second question")
	}
	assertWaitingDesign(t, f, queued)
}

func checkRejectedChoice(t *testing.T, f *fixture, turn store.DesignTurn, value *agent.MaestroResult) {
	run := seedDesignPosition(t, f, turn)
	if err := f.e.finishDesignTurn(f.ctx, turn, run, value, store.DesignTurnMeta{}, nil); err != nil {
		t.Fatal(err)
	}
	row := readDesignTurn(t, f, turn)
	if row.Decision != nil || row.Answer != "" || row.Error == "" {
		t.Fatal("published invalid question", row)
	}
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || chat.PendingChoiceID != 0 {
		t.Fatal(chat, err)
	}
}

func TestDesignerChoiceOldClient(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"send", "old tab", "queued restart", "revise restart"} {
		for _, flag := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_%t", mode, flag), func(t *testing.T) {
				t.Parallel()
				f := newDesignFixture(t, nil)
				turn := choiceClientTurn(t, f, mode, flag)
				requests := make(chan codex.Request, 3)
				f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
					requests <- req
					if n == 0 {
						return response(toolCall("reply", map[string]any{"text": "질문", "decision": designerChoice()})), nil
					}
					return response(toolCall("reply", map[string]any{"text": "old reply"})), nil
				})
				f.tick()
				finishDesigner(t, f)
				req := readDesignRequest(t, requests)
				has := false
				for _, tool := range req.Tools {
					has = has || strings.Contains(string(tool.Parameters), `"decision"`)
				}
				if has != flag {
					t.Fatal("wrong advertised capability", mode, flag, req.Tools)
				}
				row := readDesignTurn(t, f, turn)
				chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
				if err != nil || row.Error != "" || row.AcceptsChoices != flag {
					t.Fatal(row, err)
				}
				if flag {
					if len(row.Decision) == 0 || chat.PendingChoiceID != turn.ID || row.Answer != "질문" {
						t.Fatal(row, chat)
					}
				} else {
					second := readDesignRequest(t, requests)
					if !strings.Contains(briefJSON(second.Items), "tool_error:") || row.Decision != nil || chat.PendingChoiceID != 0 || row.Answer != "old reply" {
						t.Fatal(second.Items, row, chat)
					}
				}
			})
		}
	}
}

func choiceClientTurn(t *testing.T, f *fixture, mode string, flag bool) store.DesignTurn {
	if mode == "send" {
		return queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "API input", AcceptsChoices: flag})
	}
	parent := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "new page predecessor", AcceptsChoices: mode == "old tab" || flag})
	run := seedDesignPosition(t, f, parent)
	if mode == "revise restart" {
		next := &store.DesignTurnNext{Kind: "review", Text: "review source"}
		if err := f.db.AnswerDesignTurnThen(f.ctx, parent.ID, run, "reply", store.DesignTurnMeta{}, f.clock.Now(), next); err != nil {
			t.Fatal(err)
		}
		_, turns, err := f.db.DesignChat(f.ctx, parent.ChatID)
		if err != nil {
			t.Fatal(err)
		}
		review := turns[len(turns)-1]
		run = seedDesignPosition(t, f, review)
		if err := f.db.AnswerDesignTurnThen(f.ctx, review.ID, run, "changes requested", store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "revise", Text: "revise source"}); err != nil {
			t.Fatal(err)
		}
		_, turns, err = f.db.DesignChat(f.ctx, parent.ChatID)
		if err != nil {
			t.Fatal(err)
		}
		turn := turns[len(turns)-1]
		d := readDesignDelivery(t, f, turn)
		if d.SourceTurnID == nil || *d.SourceTurnID != review.ID || turn.AcceptsChoices != flag {
			t.Fatal(turn)
		}
		reopenDesignQueue(t, f)
		return readDesignTurn(t, f, turn)
	}
	turn := queueDesignInput(t, f, parent.ChatID, store.DesignTurnInput{Text: "tab or queue input", Mode: "queue", RequestID: "queued", AcceptsChoices: flag})
	if err := f.db.AnswerDesignTurn(f.ctx, parent.ID, run, "previous reply", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if mode == "queued restart" {
		reopenDesignQueue(t, f)
	}
	return turn
}

func TestDesignerChoiceAnswerContext(t *testing.T) {
	t.Parallel()
	for _, continued := range []bool{false, true} {
		t.Run(fmt.Sprint(continued), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			question, queued := newChoiceChat(t, f)
			if continued {
				designEvent(t, f, question.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "original request"}}})
				designEvent(t, f, question.RunID, agent.ModelResponse, response(toolCall("reply", map[string]any{"text": question.Answer, "decision": designerChoice()})))
				designEvent(t, f, question.RunID, agent.ToolResult, map[string]any{"call_id": "reply", "output": "ok"})
			}
			// Another chat continues even while this question is unresolved.
			other := queueDesign(t, f, 0, "other chat only")
			requests := queueRequests(t, f)
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			if !strings.Contains(briefJSON(req.Items), other.Text) || strings.Contains(briefJSON(req.Items), question.Text) {
				t.Fatal(req.Items)
			}
			answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, "b", store.DesignTurnInput{RequestID: "chosen", AcceptsChoices: true}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			f.tick()
			finishDesigner(t, f)
			req = readDesignRequest(t, requests)
			text := req.Items[len(req.Items)-1].Text
			requireText(t, text, fmt.Sprintf("source %d", question.ID), "option: b", "구현 방식을 선택하세요", "둘째")
			if strings.Contains(briefJSON(req.Items), queued.Text) || strings.Contains(briefJSON(req.Items), other.Text) {
				t.Fatal(req.Items)
			}
			if strings.HasPrefix(text, "# Turn\n") != continued {
				t.Fatal("wrong continuation path", text)
			}
			row := readDesignDelivery(t, f, answer.DesignTurn)
			if row.Answer == "" || row.Error != "" || row.SourceTurnID == nil || *row.SourceTurnID != question.ID {
				t.Fatal(row)
			}
			checkChoiceQueue(t, f, queued)
		})
	}
}

func TestDesignerChoiceResultBoundary(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"old client", "review", "draft action", "invalid", "stopped"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "question", AcceptsChoices: mode != "old client"})
			value := &agent.MaestroResult{Action: "reply", Text: "question", Decision: designerChoice()}
			if mode == "review" {
				turn.Kind = "review"
			}
			if mode == "draft action" {
				value.DraftAction = &agent.DraftAction{Action: "register", Revision: 1, Goal: "draft"}
			}
			if mode == "invalid" {
				value.Decision.Recommended = "absent"
			}
			if mode != "stopped" {
				if _, err := designChoiceResult(turn, value); err == nil {
					t.Fatal("accepted", mode)
				}
				if mode != "review" {
					checkRejectedChoice(t, f, turn, value)
				}
				return
			}
			// Stop wins before the same conditional answer+decision write.
			run := seedDesignPosition(t, f, turn)
			if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			if err := f.e.finishDesignTurn(f.ctx, turn, run, value, store.DesignTurnMeta{}, nil); err != nil {
				t.Fatal(err)
			}
			row := readDesignTurn(t, f, turn)
			if row.Decision != nil || row.Answer != "" || row.Error != store.DesignTurnStopped {
				t.Fatal(row)
			}
		})
	}
	// Keep the result type's durable shape covered separately from reply parsing.
	raw, err := json.Marshal(&agent.MaestroResult{Action: "reply", Text: "question", Decision: designerChoice()})
	if err != nil || !strings.Contains(string(raw), `"decision"`) {
		t.Fatal(string(raw), err)
	}
}
