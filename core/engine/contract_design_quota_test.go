package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignQuota(t *testing.T) {
	f := newDesignFixture(t, nil)
	f.moveMain(f.commit(map[string]string{"read.txt": "unfinished tool result"}))
	snapshot := `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 1 {
			return response(toolCall("read_file", map[string]any{"path": "read.txt"})), nil
		}
		if n == 2 {
			return codex.Response{}, fmt.Errorf("wrapped: %w", &codex.ErrQuotaReached{})
		}
		result := response(toolCall("reply", map[string]any{"text": "answered"}))
		result.Provider, result.Model = req.Provider, req.Model
		return result, nil
	})
	first, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "answered question", Model: snapshot}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.tick()
	if len(f.e.designers) == 0 {
		t.Fatalf("no job: %s", f.log.String())
	}
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	failed := queueDesign(t, f, first.ChatID, "unanswered question")
	f.tick()
	if len(f.e.designers) == 0 {
		t.Fatalf("no job: %s", f.log.String())
	}
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	awaitSignal(t, f.waitCtx, requests)
	failed = readDesignTurn(t, f, failed)
	const line = "사용량 부족 · codex / designer · 한도가 풀리거나 모델을 바꾼 뒤 이어서 보내세요"
	if failed.Error != line || failed.Answer != "" {
		t.Fatal(failed)
	}
	pending, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || pending != nil {
		t.Fatal("quota input selected again", pending, err)
	}
	f.clock.advance(f.e.settings().Limits.ProviderBackoffInitial)
	next := queueDesign(t, f, first.ChatID, "anything at all")
	f.tick()
	if len(f.e.designers) == 0 {
		t.Fatalf("no job: %s", f.log.String())
	}
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	text := briefJSON(req.Items)
	requireText(t, text, "unanswered question", "anything at all", "unfinished tool result")
	if strings.Contains(text, line) || strings.Contains(text, "## 답하지 못한 메시지") {
		t.Fatal("display error or duplicate input entered context", text)
	}
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, next).RunID)
	if err != nil || continuedNote(events) != failed.RunID {
		t.Fatal(events, err)
	}
	t.Run("answered card", checkDesignQuotaChoice)
	for _, kind := range []string{"", "revise", "review"} {
		t.Run("terminal "+kind, func(t *testing.T) {
			d := queueDesign(t, f, 0, "question and answer")
			d.Model, d.Kind = snapshot, kind
			err := f.e.finishDesignTurn(f.ctx, d, 0, nil, store.DesignTurnMeta{}, &agent.RunError{Cause: &codex.ErrQuotaReached{}})
			if err != nil {
				t.Fatal(err)
			}
			row := readDesignTurn(t, f, d)
			if row.Error == "" || row.Answer != "" {
				t.Fatal(row)
			}
		})
	}
}

func checkDesignQuotaChoice(t *testing.T) {
	f := newDesignFixture(t, nil)
	snapshot := `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	question, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "ask", Model: snapshot, AcceptsChoices: true}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	card := []byte(`{"title":"question","description":"question details","options":[{"id":"a","label":"chosen answer"}]}`)
	if err := f.db.AnswerDesignTurn(f.ctx, question.ID, 0, "question", store.DesignTurnMeta{Decision: card}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, "a", store.DesignTurnInput{RequestID: "answer"}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.finishDesignTurn(f.ctx, answer.DesignTurn, 0, nil, store.DesignTurnMeta{}, &codex.ErrQuotaReached{}); err != nil {
		t.Fatal(err)
	}
	room, _, err := f.db.DesignChat(f.ctx, question.ChatID)
	if err != nil || room.PendingChoiceID != 0 {
		t.Fatal("quota reopened answered card", room, err)
	}
	failed := readDesignTurn(t, f, answer.DesignTurn)
	if failed.Kind != "answer" || failed.Answer != "" || !strings.HasPrefix(failed.Error, "사용량 부족") {
		t.Fatal(failed)
	}
	requireText(t, failed.Text, "question details", "chosen answer")
	if strings.Contains(designConversationBlock(failed), failed.Error) {
		t.Fatal("quota entered question-answer context")
	}
	pending, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || pending != nil {
		t.Fatal(pending, err)
	}
	if _, err := f.db.AcceptDesignTurn(f.ctx, question.ChatID, store.DesignTurnInput{Text: "anything next"}, f.clock.Now()); err != nil {
		t.Fatal("answered card blocked next input", err)
	}
}

func TestDesignReviseModel(t *testing.T) {
	t.Run("saved catalog", func(t *testing.T) {
		f := newDesignFixture(t, nil)
		turn := queueDesign(t, f, 0, "question")
		if err := f.db.SetDesignChatModel(f.ctx, turn.ChatID, "", f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		for _, shown := range []bool{false, true} {
			names := `[]`
			if shown {
				names = `["codex:catalog-only"]`
			}
			f.write(".theora/config/theora.json", `{"roles":{"reviewer":{"provider":"codex","model":"catalog-only","effort":"high"}},"models":{"shown":`+names+`,"capabilities":{"codex:catalog-only":{"context_tokens":1234}}}}`)
			model, err := f.e.designReviseModel(f.ctx, turn.ChatID)
			if !shown {
				if err == nil || !strings.Contains(err.Error(), "context_tokens") {
					t.Fatal("hidden capability resolved a window", model, err)
				}
			} else if err != nil || !strings.Contains(model, `"context_tokens":1234`) {
				t.Fatal(model, err)
			}
		}
	})
	f := newDesignFixture(t, nil)
	f.write(".theora/config/theora.json", `{"roles":{"reviewer":[{"provider":"codex","model":"first","effort":"high","context_tokens":1234},{"provider":"codex","model":"other","effort":"low","context_tokens":100}]}}`)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	if err := f.db.SetDesignChatModel(f.ctx, turn.ChatID, "", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	result := &designReviewResult{Revision: 1, Review: &agent.Review{Verdict: "changes_requested", Summary: "fix"}}
	if err := f.e.finishDesignReview(f.ctx, turn, 0, result, store.DesignTurnMeta{}, nil); err != nil {
		t.Fatal(err)
	}
	room, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	next := turns[len(turns)-1]
	if next.Kind != "revise" || next.Model != room.Model || !strings.Contains(next.Model, `"model":"first"`) || !strings.Contains(next.Model, `"context_tokens":1234`) || strings.Contains(next.Model, "fallback") {
		t.Fatal(room, next)
	}
}

func TestDesignUnansweredContext(t *testing.T) {
	for _, line := range []string{"quota", "stopped", "arbitrary display error"} {
		rows := []store.DesignDelivery{{DesignTurn: store.DesignTurn{ID: 1, Answer: "prior answer"}}, {DesignTurn: store.DesignTurn{ID: 2, Text: "question and answer", Error: line, Attachments: []store.DesignAttachmentInfo{{Name: "file.txt"}}}, PreviousTurnID: new(int64)}, {DesignTurn: store.DesignTurn{ID: 3}, PreviousTurnID: new(int64)}}
		*rows[1].PreviousTurnID, *rows[2].PreviousTurnID = 1, 2
		prior, missed := designPrevious(rows, 3, nil)
		if prior.ID != 1 || len(missed) != 1 {
			t.Fatal(prior, missed)
		}
		for _, text := range []string{designConversationBlock(rows[1].DesignTurn), assistantConversation([]store.DesignTurn{rows[1].DesignTurn}, 3)} {
			requireText(t, text, "question and answer", "file.txt")
			if strings.Contains(text, line) {
				t.Fatal("display error leaked", text)
			}
		}
	}
}
