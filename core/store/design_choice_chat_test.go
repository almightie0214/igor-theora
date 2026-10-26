package store

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNewChatChoice(t *testing.T) {
	for _, option := range []string{"new-chat", "stay", "rollback"} {
		t.Run(option, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			d, _, run := choiceSource(t, s)
			_, err := s.db.Exec(`UPDATE design_chats SET queue_paused=1 WHERE id=?`, d.ChatID)
			designError(t, err, nil)
			card := json.RawMessage(`{"questions":[{"title":"새 주제","options":[{"id":"new-chat","label":"새 대화"},{"id":"stay","label":"여기"}],"recommended":"new-chat"},{"title":"기존 주제","options":[{"id":"continue","label":"진행"}],"recommended":"continue"}]}`)
			designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "어디서 할까요", DesignTurnMeta{Decision: card}, at), nil)
			designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
			if option == "rollback" {
				_, err = s.db.Exec(`CREATE TRIGGER reject_choice BEFORE UPDATE OF queue_paused ON design_chats BEGIN SELECT RAISE(ABORT,'no answer'); END`)
				designError(t, err, nil)
			}
			selected := option
			if option == "rollback" {
				selected = "new-chat"
			}
			input := DesignTurnInput{RequestID: "choice"}
			answers := []DesignAnswer{{OptionID: selected}, {OptionID: "continue"}}
			if option == "new-chat" {
				input.Attachments = []DesignAttachment{{Name: "reply.txt", Mime: "text/plain", Data: []byte("next steps")}}
				answers[0].Text, answers[0].Files = "이어 주세요", 1
			}
			answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
			if option == "rollback" {
				if err == nil {
					t.Fatal("answer should fail")
				}
				queueCounts(t, s, 1, 2, 1)
				chat, _ := readDesignChat(t, s, d.ChatID)
				if chat.PendingChoiceID != d.ID {
					t.Fatal(chat)
				}
				return
			}
			designError(t, err, nil)
			checkNewChatAnswer(t, s, d, answer, answers)
			if option == "new-chat" {
				checkNewChatRetry(t, s, d, answer, answers, input)
			}
		})
	}
}

func checkNewChatAnswer(t *testing.T, s *Store, d, answer DesignDelivery, answers []DesignAnswer) {
	ctx := context.Background()
	chats, err := s.DesignChats(ctx)
	designError(t, err, nil)
	if len(chats) != 1 || answer.ChatID != d.ChatID || answer.Kind != "answer" || answer.Delivery != "ready" || answer.Answer != "" || strings.Contains(answer.Text, "옮겼습니다") {
		t.Fatal(chats, answer)
	}
	var stored []DesignAnswer
	designError(t, json.Unmarshal(answer.Answers, &stored), nil)
	if !reflect.DeepEqual(stored, answers) {
		t.Fatal(stored, answers)
	}
	chat, _ := readDesignChat(t, s, d.ChatID)
	state, err := s.DesignInputState(ctx, d.ChatID)
	designError(t, err, nil)
	if state.QueuePaused || chat.PendingChoiceID != 0 {
		t.Fatal(chat, state)
	}
}

func checkNewChatRetry(t *testing.T, s *Store, d, answer DesignDelivery, answers []DesignAnswer, input DesignTurnInput) {
	ctx, at := context.Background(), designAt()
	again, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	designError(t, err, nil)
	if again.ID != answer.ID || again.Delivery != answer.Delivery || again.Answer != answer.Answer {
		t.Fatal(again)
	}
	chats, err := s.DesignChats(ctx)
	designError(t, err, nil)
	if len(chats) != 1 {
		t.Fatal(chats)
	}
	rows, err := s.DesignDeliveries(ctx, d.ChatID)
	designError(t, err, nil)
	count := 0
	for _, row := range rows {
		if row.Kind == "answer" {
			count++
		}
	}
	if count != 1 {
		t.Fatal(rows)
	}
}
