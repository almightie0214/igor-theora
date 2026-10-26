package store

import (
	"context"
	"encoding/json"
	"fmt"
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
			_, err := s.db.Exec(`UPDATE design_chats SET mode='unrestricted',folders='["C:/work"]' WHERE id=?`, d.ChatID)
			designError(t, err, nil)
			text := strings.Repeat("주", 65) + "\nsecond line"
			_, err = s.db.Exec(`UPDATE design_turns SET text=? WHERE id=?`, text, d.ID)
			designError(t, err, nil)
			designError(t, insertDesignChoiceFile(s, d.ID), nil)
			card := json.RawMessage(`{"questions":[{"title":"새 주제","options":[{"id":"new-chat","label":"새 대화"},{"id":"stay","label":"여기"}],"recommended":"new-chat"}]}`)
			designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "어디서 할까요", DesignTurnMeta{Decision: card}, at), nil)
			designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
			if option == "rollback" {
				_, err = s.db.Exec(`CREATE TRIGGER reject_move BEFORE UPDATE OF answer ON design_turns BEGIN SELECT RAISE(ABORT,'no move'); END`)
				designError(t, err, nil)
			}
			selected := option
			if option == "rollback" {
				selected = "new-chat"
			}
			input := DesignTurnInput{RequestID: "move"}
			answers := []DesignAnswer{{OptionID: selected}}
			if option == "new-chat" {
				input.Attachments = []DesignAttachment{{Name: "reply.txt", Mime: "text/plain", Data: []byte("next steps")}}
				answers[0].Text, answers[0].Files = "이어 주세요", 1
			}
			answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
			if option == "rollback" {
				if err == nil {
					t.Fatal("move should fail")
				}
				var count int
				designError(t, s.db.QueryRow(`SELECT count(*) FROM design_chats`).Scan(&count), nil)
				if count != 1 {
					t.Fatal("partial chat", count)
				}
				chat, _ := readDesignChat(t, s, d.ChatID)
				if chat.PendingChoiceID != d.ID {
					t.Fatal(chat)
				}
				return
			}
			designError(t, err, nil)
			chats, err := s.DesignChats(ctx)
			designError(t, err, nil)
			if option == "stay" {
				if len(chats) != 1 || answer.Delivery != "ready" || answer.Answer != "" {
					t.Fatal(chats, answer)
				}
				return
			}
			checkNewChat(t, s, d, answer, answers, input, text, card, chats)
		})
	}
}

func insertDesignChoiceFile(s *Store, turn int64) error {
	_, err := s.db.Exec(`INSERT INTO design_attachments(turn_id,name,mime,size,data) VALUES(?,'memo.txt','text/plain',11,?)`, turn, []byte("copied data"))
	return err
}

func checkNewChat(t *testing.T, s *Store, d, answer DesignDelivery, answers []DesignAnswer, input DesignTurnInput, text string, card json.RawMessage, chats []DesignChat) {
	if len(chats) != 2 {
		t.Fatal(chats)
	}
	var target DesignChat
	for _, c := range chats {
		if c.ID != d.ChatID {
			target = c
		}
	}
	if target.Title != strings.Repeat("주", 60) || target.Mode != "unrestricted" || !reflect.DeepEqual(target.Folders, []string{"C:/work"}) {
		t.Fatal(target)
	}
	if answer.Delivery != "done" || answer.Answer != fmt.Sprintf("새 대화 %d로 옮겼습니다", target.ID) {
		t.Fatal(answer)
	}
	checkNewChatRetry(t, s, d, answer, answers, input)
	checkNewChatTurns(t, s, target.ID, d, answer, text, card)
}

func checkNewChatTurns(t *testing.T, s *Store, chat int64, origin, answer DesignDelivery, text string, card json.RawMessage) {
	ctx := context.Background()
	rows, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	first, second := rows[0], rows[1]
	if first.Kind != "" || first.Delivery != "done" || first.Text != text || first.Answer != "어디서 할까요" || string(first.Decision) != string(card) {
		t.Fatal(first)
	}
	if first.RunID != 0 || first.RequestID != "" || first.Notice != "" || !first.AnsweredAt.Equal(designAt()) || first.AcceptsChoices != origin.AcceptsChoices {
		t.Fatal(first)
	}
	checkNewChatAnswer(t, first.ID, second, answer)
	checkNewChatFiles(t, s, chat, first, second)
}

func checkNewChatAnswer(t *testing.T, source int64, second, answer DesignDelivery) {
	if second.Kind != "answer" || second.Delivery != "ready" || second.SourceTurnID == nil || *second.SourceTurnID != source || second.Text != answer.Text || string(second.Answers) != string(answer.Answers) {
		t.Fatal(second, answer)
	}
	if second.RunID != 0 || second.RequestID != "" || second.Complete() || second.AcceptsChoices != answer.AcceptsChoices {
		t.Fatal(second)
	}
}

func checkNewChatFiles(t *testing.T, s *Store, chat int64, first, second DesignDelivery) {
	if len(first.Attachments) != 1 || first.Attachments[0].Name != "memo.txt" || len(second.Attachments) != 1 || second.Attachments[0].Name != "reply.txt" {
		t.Fatal(first.Attachments, second.Attachments)
	}
	data, err := s.DesignAttachments(context.Background(), chat)
	designError(t, err, nil)
	if len(data) != 2 || data[0].TurnID != first.ID || string(data[0].Data) != "copied data" || data[1].TurnID != second.ID || string(data[1].Data) != "next steps" {
		t.Fatal(data)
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
	if err != nil || len(chats) != 2 {
		t.Fatal(chats, err)
	}
}
