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
			answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: selected}}, input, at)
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
			checkNewChat(t, s, d, answer, selected, input, text, chats)
		})
	}
}

func insertDesignChoiceFile(s *Store, turn int64) error {
	_, err := s.db.Exec(`INSERT INTO design_attachments(turn_id,name,mime,size,data) VALUES(?,'memo.txt','text/plain',11,?)`, turn, []byte("copied data"))
	return err
}

func checkNewChat(t *testing.T, s *Store, d, answer DesignDelivery, selected string, input DesignTurnInput, text string, chats []DesignChat) {
	ctx := context.Background()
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
	rows, err := s.DesignDeliveries(ctx, target.ID)
	designError(t, err, nil)
	if len(rows) != 1 || rows[0].Delivery != "ready" || rows[0].Text != text || len(rows[0].Attachments) != 1 {
		t.Fatal(rows)
	}
	data, err := s.DesignAttachments(ctx, target.ID)
	designError(t, err, nil)
	if len(data) != 1 || string(data[0].Data) != "copied data" {
		t.Fatal(data)
	}
	if answer.Delivery != "done" || answer.Answer != fmt.Sprintf("새 대화 %d로 옮겼습니다", target.ID) {
		t.Fatal(answer)
	}
	checkNewChatRetry(t, s, d, answer, selected, input)
}

func checkNewChatRetry(t *testing.T, s *Store, d, answer DesignDelivery, selected string, input DesignTurnInput) {
	ctx, at := context.Background(), designAt()
	again, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: selected}}, input, at)
	designError(t, err, nil)
	if again.ID != answer.ID {
		t.Fatal(again)
	}
	chats, err := s.DesignChats(ctx)
	if err != nil || len(chats) != 2 {
		t.Fatal(chats, err)
	}
}
