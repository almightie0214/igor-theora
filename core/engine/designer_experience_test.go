package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Exercise two model-produced questions across engine/store reopen, rather than
// seeding a card. Pending cards own no worker; only executed inputs reach the
// continuation. A decision free-text answer is not a draft-delete confirmation.
func TestDesignerChatQuestionRestart(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := make(chan codex.Request, 8)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		args := map[string]any{"text": "final answer"}
		if n < 2 {
			args["decision"] = designerChoice()
		}
		return response(toolCall("reply", args)), nil
	})
	question := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "ask twice", AcceptsChoices: true})
	queued := waitingDesign(t, f, question.ChatID, "ONLY_AFTER_BOTH_ANSWERS", []store.DesignAttachment{{Name: "waiting.txt", Mime: "text/plain", Data: []byte("ONLY_QUEUED_BYTES")}})
	cancelled := waitingDesign(t, f, question.ChatID, "NEVER_CANCELLED_TEXT", []store.DesignAttachment{{Name: "cancel.png", Mime: "image/png", Data: designPNG(t, 0, 7)}})
	d := readDesignDelivery(t, f, cancelled)
	if _, err := f.db.CancelDesignQueue(f.ctx, d.ChatID, d.ID, d.EditVersion, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	draft := []byte(briefJSON(draftGoal("draft")))
	if _, err := f.db.SaveDesignDraft(f.ctx, question.ChatID, draft, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.tick()
	finishDesigner(t, f)
	checkChatConsumed(t, readDesignRequest(t, requests), false)
	first := readDesignTurn(t, f, question)
	if len(first.Decision) == 0 {
		t.Fatal("model did not publish question", first)
	}
	reopenDesignQueue(t, f)
	assertWaitingDesign(t, f, queued)
	firstAnswer := chatChoiceAnswer(t, f, question, "a", "first", "")
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	checkChatConsumed(t, req, false)
	requireText(t, req.Items[len(req.Items)-1].Text, "# Choice answer", "option: a")
	checkDesignPredecessor(t, f, firstAnswer, question.ID)
	second := readDesignTurn(t, f, firstAnswer)
	if len(second.Decision) == 0 {
		t.Fatal("answer did not produce next question", second)
	}
	reopenDesignQueue(t, f)
	assertWaitingDesign(t, f, queued)
	lastAnswer := chatChoiceAnswer(t, f, firstAnswer, "", "second", "  초안삭제 r1\n원문 답  ")
	f.tick()
	finishDesigner(t, f)
	req = readDesignRequest(t, requests)
	checkChatConsumed(t, req, false)
	requireText(t, req.Items[len(req.Items)-1].Text, "# Choice answer", "초안삭제 r1\n원문 답")
	checkDesignPredecessor(t, f, lastAnswer, firstAnswer.ID)
	c, _, err := f.db.DesignChat(f.ctx, question.ChatID)
	if err != nil || string(c.Draft) != string(draft) || c.PendingChoiceID != 0 {
		t.Fatal("answer deleted draft or left pending question", c, err)
	}
	reopenDesignQueue(t, f)
	f.tick()
	finishDesigner(t, f)
	checkChatConsumed(t, readDesignRequest(t, requests), true)
	checkDesignPredecessor(t, f, queued, lastAnswer.ID)
	d = readDesignDelivery(t, f, cancelled)
	if d.Delivery != "cancelled" || d.RunID != 0 {
		t.Fatal("cancelled image dispatched", d)
	}
	if f.provider.count("/designer") != 4 || len(requests) != 0 {
		t.Fatal("duplicated provider call")
	}
	t.Log("model question -> reopen -> answer -> new question -> reopen -> free answer -> reopen -> FIFO; cancelled image and unsent queue excluded from consumed requests")
}

func TestDesignerChatReviewInputs(t *testing.T) {
	t.Parallel()
	f, review, _ := newReviewRegistration(t)
	cancelled := waitingDesign(t, f, review.ChatID, "NEVER_CANCELLED_TEXT", []store.DesignAttachment{
		{Name: "hidden-review.txt", Mime: "text/plain", Data: []byte("NEVER_CANCELLED_BYTES")},
		{Name: "hidden-review.png", Mime: "image/png", Data: designPNG(t, 0, 9)},
	})
	d := readDesignDelivery(t, f, cancelled)
	if _, err := f.db.CancelDesignQueue(f.ctx, d.ChatID, d.ID, d.EditVersion, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designReviewResponse(), nil
	})
	runDesignRequest(t, f)
	req := readDesignRequest(t, requests)
	checkChatConsumed(t, req, false)
	for _, value := range []string{"NEVER_CANCELLED_BYTES", "hidden-review.txt", "hidden-review.png"} {
		if strings.Contains(briefJSON(req.Items), value) {
			t.Fatal("cancelled attachment leaked into reviewer packet", value)
		}
	}
	row := readDesignTurn(t, f, review)
	if row.Error != "" || row.Answer == "" || f.provider.count("/reviewer") != 1 {
		t.Fatal("review did not complete once", row)
	}
	t.Log("independent reviewer consumed actual source packet without cancelled text, text attachment or image")
}

func chatChoiceAnswer(t *testing.T, f *fixture, source store.DesignTurn, option, id, text string) store.DesignTurn {
	answer, err := f.db.AnswerDesignChoice(f.ctx, source.ChatID, source.ID, option, store.DesignTurnInput{RequestID: id, Text: text, AcceptsChoices: true}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return answer.DesignTurn
}

func checkChatConsumed(t *testing.T, req codex.Request, queue bool) {
	text := briefJSON(req.Items)
	if strings.Contains(text, "NEVER_CANCELLED_TEXT") {
		t.Fatal("cancelled text leaked into model input")
	}
	for _, item := range req.Items {
		if len(item.Images) != 0 {
			t.Fatal("cancelled image leaked into model input")
		}
	}
	for _, value := range []string{"ONLY_AFTER_BOTH_ANSWERS", "ONLY_QUEUED_BYTES"} {
		if strings.Contains(text, value) != queue {
			t.Fatal("wrong queue visibility in consumed request", value, queue, text)
		}
	}
}
