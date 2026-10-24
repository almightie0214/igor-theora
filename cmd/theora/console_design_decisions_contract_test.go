package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func caseConsoleDesignDecision(t *testing.T) {
	testHome(t)
	for _, text := range []string{"등록 g r1", "등록하자"} {
		t.Run(text, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", "answered")
			before, _ := designDecisionChat(t, s, chat)
			wakes := 0
			c.wakeEngine = func(string, string) { wakes++ }
			designStatus(t, designPost(h, "/design/send", chat, 0, text), 200, `"turn":`)
			after, turns := designDecisionChat(t, s, chat)
			if !after.Pending || after.Revision != before.Revision || string(after.Draft) != string(before.Draft) || len(turns) != 2 || turns[1].Text != text || turns[1].Answer != "" || turns[1].Kind != "" || after.GoalID != "" || after.RegisteringRevision != nil || wakes != 1 {
				t.Fatal(after, turns, wakes)
			}
			if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal(err)
			}
		})
	}
	t.Run("no chat proposal", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		designStatus(t, designPost(h, "/design/send", 0, 0, "등록 g r1"), 200, `"turn":`)
		chats, err := s.DesignChats(context.Background())
		if err != nil || len(chats) != 1 || !chats[0].Pending {
			t.Fatal(chats, err)
		}
	})
}

func designDecisionChat(t *testing.T, s *store.Store, chat int64) (store.DesignChat, []store.DesignTurn) {
	c, turns, err := s.DesignChat(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	return c, turns
}

func designOldDecision(t *testing.T, dir string, s *store.Store, chat int64) {

	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Format(time.RFC3339)
	_, err = db.Exec(`INSERT INTO design_turns(chat_id,text,created_at,answer,answered_at) VALUES(?,?,?,?,?)`, chat, "등록 g r1", at, "Goal 등록을 처리하고 있습니다.", at)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	if _, err := s.BeginDesignRegistration(context.Background(), chat, 1); err != nil {
		t.Fatal(err)
	}
}

func designProposed(t *testing.T, s *store.Store, card, action, state string) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "proposal request", Attachments: []store.DesignAttachment{{Name: "notes.txt", Mime: "text/plain", Data: []byte("keep these notes")}}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDesignDraft(ctx, chat, []byte(card), at); err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"action":"reply","text":"proposal","draft_action":{"action":%q,"revision":1,"goal":"g"}}`, action)
	if state == "absent" {
		result = `{"action":"reply","text":"ordinary answer"}`
	}
	if err := s.FinishRun(ctx, run, "succeeded", "", result, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(ctx, turn, run); err != nil {
		t.Fatal(err)
	}
	finishDesignProposed(t, s, chat, turn, run, state, at)
	return chat
}

func designRefused(t *testing.T, h http.Handler, s *store.Store, chat int64, body string, code int) {
	before, turns := designDecisionChat(t, s, chat)
	designStatus(t, consolePost(h, "/design/send", body), code, "")
	after, now := designDecisionChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("refusal changed chat or turns", before, after, turns, now)
	}
}

func finishDesignProposed(t *testing.T, s *store.Store, chat, turn, run int64, state string, at time.Time) {
	ctx := context.Background()
	var err error
	switch state {
	case "pending":
		return
	case "stopped", "lost answer":
		err = s.StopDesignTurn(ctx, chat, turn, at)
		if state == "lost answer" && err == nil {
			if err := s.AnswerDesignTurn(ctx, turn, run, "late proposal", store.DesignTurnMeta{}, at); err == nil {
				t.Fatal("late answer won")
			}
		}
	case "failed":
		err = s.FailDesignTurn(ctx, turn, run, "설계자가 답하지 못했습니다", store.DesignTurnMeta{})
	case "different run":
		other, startErr := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
		if startErr != nil {
			t.Fatal(startErr)
		}
		if err := s.FinishRun(ctx, other, "succeeded", "", `{}`, store.Usage{}, at); err != nil {
			t.Fatal(err)
		}
		err = s.AnswerDesignTurn(ctx, turn, other, "other answer", store.DesignTurnMeta{}, at)
	default:
		err = s.AnswerDesignTurn(ctx, turn, run, "proposal", store.DesignTurnMeta{}, at)
	}
	if err != nil {
		t.Fatal(err)
	}
}
