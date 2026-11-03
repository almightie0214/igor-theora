package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignQuota(t *testing.T) {
	t.Run("unanswered input", checkDesignQuotaUnanswered)
	t.Run("answered card", checkDesignQuotaChoice)
	for _, kind := range []string{"", "revise", "review"} {
		testBody := func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			f := newDesignFixture(t, nil)
			d := queueDesign(t, f, 0, "question and answer")
			d.Model, d.Kind = `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`, kind
			err := f.e.finishDesignTurn(f.ctx, d, 0, nil, store.DesignTurnMeta{}, &agent.RunError{Cause: &codex.ErrQuotaReached{}})
			designOK(t, err)
			row := readDesignTurn(t, f, d)
			if row.Error == "" || row.Answer != "" {
				t.Fatal(row)
			}
		}
		t.Run("terminal "+kind, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}

func checkDesignQuotaUnanswered(t *testing.T) {
	synctest.Test(t, bubbleCheckDesignQuotaUnanswered)
}

func bubbleCheckDesignQuotaUnanswered(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	f := newDesignFixture(t, nil)
	f.moveMain(f.commit(map[string]string{"read.txt": "unfinished tool result"}))
	f.write("read.txt", "unfinished tool result")
	snapshot := `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 1 {
			return response(toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, "read.txt")})), nil
		}
		if n == 2 {
			requireText(t, briefJSON(req.Items), "unfinished tool result")
			return codex.Response{}, fmt.Errorf("wrapped: %w", &codex.ErrQuotaReached{})
		}
		result := response(toolCall("reply", map[string]any{"text": "answered"}))
		result.Provider, result.Model = req.Provider, req.Model
		return result, nil
	})
	first, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "answered question", Model: snapshot}, f.clock.Now())
	designOK(t, err)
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
	pending, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(pending) != 0 {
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
	text := req.Items[0].Text
	requireText(t, text, "unanswered question", "anything at all", "## 답하지 못한 메시지")
	if strings.Contains(text, line) || strings.Contains(text, "unfinished tool result") {
		t.Fatal("display error or earlier tool result entered context", text)
	}
	if strings.Count(text, "unanswered question") != 1 {
		t.Fatal("the unanswered input is repeated", text)
	}
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, next).RunID)
	if err != nil || continuedNote(events) != 0 {
		t.Fatal("chat turn continued an earlier run", events, err)
	}
}

func checkDesignQuotaChoice(t *testing.T) {
	synctest.Test(t, bubbleCheckDesignQuotaChoice)
}

func bubbleCheckDesignQuotaChoice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newDesignFixture(t, nil)
	snapshot := `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`
	question, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "ask", Model: snapshot, AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
	card := []byte(`{"questions":[{"title":"question","description":"question details","options":[{"id":"a","label":"chosen answer"},{"id":"b","label":"other"}],"recommended":"a"}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, question.ID, 0, "question", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, question.ChatID, question.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "answer"}, f.clock.Now())
	designOK(t, err)
	designOK(t, f.e.finishDesignTurn(f.ctx, answer.DesignTurn, 0, nil, store.DesignTurnMeta{}, &codex.ErrQuotaReached{}))
	room, _, err := f.db.DesignChat(f.ctx, question.ChatID)
	if err != nil || room.PendingChoiceID != 0 {
		t.Fatal("quota reopened answered card", room, err)
	}
	failed := readDesignTurn(t, f, answer.DesignTurn)
	if failed.Kind != "answer" || failed.Answer != "" || !strings.HasPrefix(failed.Error, "사용량 부족") {
		t.Fatal(failed)
	}
	if failed.Text != "question: chosen answer" {
		t.Fatal(failed.Text)
	}
	pending, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	next, err := f.db.AcceptDesignTurn(f.ctx, question.ChatID, store.DesignTurnInput{Text: "anything next", Model: snapshot}, f.clock.Now())
	if err != nil {
		t.Fatal("answered card blocked next input", err)
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "answer after quota"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	text := req.Items[0].Text
	requireText(t, text, "question details", failed.Text, "anything next")
	if strings.Contains(text, failed.Error) || readDesignTurn(t, f, next.DesignTurn).Answer != "answer after quota" {
		t.Fatal("quota entered question-answer context or prevented its next answer", text)
	}
}

func TestDesignReviseModel(t *testing.T) {
	testBody := func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		f := newDesignFixture(t, nil)
		turn := queueDesign(t, f, 0, "question")
		designOK(t, f.db.SetDesignChatModel(f.ctx, turn.ChatID, "", f.clock.Now()))
		for _, shown := range []bool{false, true} {
			names := `[]`
			if shown {
				names = `["codex:catalog-only"]`
			}
			f.writeSettings(`{"roles":{"reviewer":{"provider":"codex","model":"catalog-only","effort":"high"}},"models":{"shown":` + names + `,"capabilities":{"codex:catalog-only":{"context_tokens":1234}}}}`)
			model, err := f.e.designReviseModel(f.ctx, turn.ChatID)
			if !shown {
				if err == nil || !strings.Contains(err.Error(), "창을 모른다") {
					t.Fatal("hidden capability resolved a window", model, err)
				}
			} else if err != nil || !strings.Contains(model, `"context_tokens":1234`) {
				t.Fatal(model, err)
			}
		}
	}
	t.Run("saved catalog", func(t *testing.T) { synctest.Test(t, testBody) })
	t.Run("first reviewer", checkDesignReviseFirstReviewer)
}

func checkDesignReviseFirstReviewer(t *testing.T) {
	synctest.Test(t, bubbleCheckDesignReviseFirstReviewer)
}

func bubbleCheckDesignReviseFirstReviewer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newDesignFixture(t, nil)
	f.writeSettings(`{"roles":{"reviewer":[{"provider":"codex","model":"first","effort":"high"},{"provider":"codex","model":"other","effort":"low"}]},"models":{"shown":["codex:first"],"capabilities":{"codex:first":{"context_tokens":1234}}}}`)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	designOK(t, f.db.SetDesignChatModel(f.ctx, turn.ChatID, "", f.clock.Now()))
	result := &designReviewResult{Revision: 1, Review: &agent.Review{Verdict: "changes_requested", Summary: "fix"}}
	designOK(t, f.e.finishDesignReview(f.ctx, turn, 0, result, store.DesignTurnMeta{}, nil))
	room, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	designOK(t, err)
	next := turns[len(turns)-1]
	if next.Kind != "revise" || next.Model != room.Model || !strings.Contains(next.Model, `"model":"first"`) || !strings.Contains(next.Model, `"context_tokens":1234`) || strings.Contains(next.Model, "fallback") {
		t.Fatal(room, next)
	}
}

func TestDesignUnansweredContext(t *testing.T) {
	for _, line := range []string{"quota", "stopped", "arbitrary display error"} {
		rows := []store.DesignDelivery{{DesignTurn: store.DesignTurn{ID: 1, Answer: "prior answer"}}, {DesignTurn: store.DesignTurn{ID: 2, Text: "question and answer", Error: line, Attachments: []store.DesignAttachmentInfo{{Name: "file.txt"}}}}, {DesignTurn: store.DesignTurn{ID: 3}}}
		turns := designTurns(rows)
		text := assistantConversation(turns, 3, "Theora", store.DesignChat{})
		requireText(t, text, "question and answer", "## 답하지 못한 메시지", "첨부 1개는 다시 보내지 않았다", "prior answer")
		if strings.Contains(text, line) {
			t.Fatal("display error leaked", text)
		}
	}
}
