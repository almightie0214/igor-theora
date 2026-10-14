package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Seed saved proposals without running a provider.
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

func designReopen(t *testing.T, dir string, s *store.Store) *store.Store {
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})
	return opened
}

func designDecisionChat(t *testing.T, s *store.Store, chat int64) (store.DesignChat, []store.DesignTurn) {
	c, turns, err := s.DesignChat(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	return c, turns
}

func designRefused(t *testing.T, h http.Handler, s *store.Store, chat int64, body string, code int) {
	before, turns := designDecisionChat(t, s, chat)
	designStatus(t, consolePost(h, "/design/send", body), code, "")
	after, now := designDecisionChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("refusal changed chat or turns", before, after, turns, now)
	}
}

func TestConsoleDesignDecision(t *testing.T) {
	t.Run("delete", func(t *testing.T) {
		dir, s, c, h := writeConsole(t)
		c.models = func(context.Context, string, string) (consoleModelList, error) {
			t.Error("confirmation queried models")
			return consoleModelList{}, errors.New("offline")
		}
		chat := designProposed(t, s, issueSpec, "delete", "answered")
		before, turns := designDecisionChat(t, s, chat)
		attachments, err := s.DesignAttachments(context.Background(), chat)
		if err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"chat":%d,"text":" \n초안삭제 r1\t ","model":{"provider":"invalid","model":"offline","effort":"invalid"}}`, chat)
		designStatus(t, consolePost(h, "/design/send", body), 200, `"turn":`)
		s = designReopen(t, dir, s)
		after, now := designDecisionChat(t, s, chat)
		assertDesignDecisionTurn(t, s, before, turns, after, now)
		data, err := s.DesignAttachments(context.Background(), chat)
		if err != nil || !reflect.DeepEqual(attachments, data) {
			t.Fatal(data, err)
		}
		if len(after.Draft) != 0 || after.Revision != 2 || !strings.Contains(now[1].Answer, "삭제했습니다") {
			t.Fatal(after, now)
		}
		if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal(err)
		}
		designRefused(t, designFresh(dir, s), s, chat, fmt.Sprintf(`{"chat":%d,"text":"초안삭제 r1"}`, chat), 409)
	})
	for _, text := range []string{"등록 g r1", "등록하자"} {
		t.Run(text, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", "answered")
			before, _ := designDecisionChat(t, s, chat)
			wakes := 0
			c.wakeSettings = func(string) { wakes++ }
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
	t.Run("refusals", testDesignDecisionRefusals)
	t.Run("no chat proposal", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		designStatus(t, designPost(h, "/design/send", 0, 0, "초안삭제 r1"), 409, "제안이 없습니다")
		chats, err := s.DesignChats(context.Background())
		if err != nil || len(chats) != 0 {
			t.Fatal(chats, err)
		}
		designStatus(t, designPost(h, "/design/send", 0, 0, "등록 g r1"), 200, `"turn":`)
		chats, err = s.DesignChats(context.Background())
		if err != nil || len(chats) != 1 || !chats[0].Pending {
			t.Fatal(chats, err)
		}
	})
}

func assertDesignDecisionTurn(t *testing.T, s *store.Store, before store.DesignChat, turns []store.DesignTurn, after store.DesignChat, now []store.DesignTurn) {
	if len(now) != 2 || !reflect.DeepEqual(turns, now[:1]) || before.Title != after.Title || after.Pending || after.RegisteringRevision != nil {
		t.Fatal("decision changed conversation or left a lock", after, now)
	}
	if now[1].RunID != 0 || now[1].Model != "" || now[1].Answer == "" || now[1].AnsweredAt.IsZero() {
		t.Fatal("confirmation is not a completed run-free turn", now[1])
	}
	pending, err := s.PendingDesignTurn(context.Background())
	if err != nil || pending != nil {
		t.Fatal("confirmation queued designer", pending, err)
	}
}

func testDesignDecisionRefusals(t *testing.T) {
	for _, state := range []string{"answered", "absent", "pending", "stopped", "failed", "lost answer", "different run", "stale draft"} {
		t.Run(state, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				t.Error("refusal queried models")
				return consoleModelList{}, nil
			}
			chat := designProposed(t, s, issueSpec, "delete", state)
			if state == "stale draft" {
				if _, err := s.SaveDesignDraft(context.Background(), chat, []byte(issueSpec), time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			texts := []string{"초안삭제 r1"}
			if state == "answered" {
				texts = []string{"초안삭제 r2", "초안삭제 r01", "초안삭제  r1"}
			}
			for _, text := range texts {
				designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":%q,"model":{"provider":"bad","model":"m","effort":"bad"}}`, chat, text), 409)
			}
			designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":"초안삭제 r1","attachments":[{"name":"x","mime":"text/plain","data":"eA=="}]}`, chat), 400)
		})
	}
}

func TestConsoleDesignDecisionLocks(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat := designProposed(t, s, issueSpec, "delete", "answered")
	_, turn, err := s.AddDesignTurn(context.Background(), chat, store.DesignTurnInput{Text: "registration request"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerDesignTurnThen(context.Background(), turn, 0, "review requested", store.DesignTurnMeta{}, time.Now(), &store.DesignTurnNext{Kind: "review", Text: "설계 리뷰 · g r1"}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"등록 g r1", "new message", "초안삭제 r1"} {
		designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":%q}`, chat, text), 409)
	}
	if _, err := s.BeginDesignRegistration(context.Background(), chat, 1); !errors.Is(err, store.ErrDesignTurnPending) {
		t.Fatal(err)
	}
}

func TestConsoleDesignDecisionErrors(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat := designProposed(t, s, issueSpec, "register", "answered")
	// A registration-shaped message must now use ordinary model validation.
	designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":"등록 g r1","model":{"provider":"bad","model":"m","effort":"bad"}}`, chat), 400)
	t.Run("left marker", testDesignDecisionMarker)
}

func designOldDecision(t *testing.T, dir string, s *store.Store, chat int64) {
	// Old UI confirmations had SQL NULL run_id, not a run with ID zero.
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

func testDesignDecisionMarker(t *testing.T) {
	for _, goalExists := range []bool{false, true} {
		t.Run(fmt.Sprint(goalExists), func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", "answered")
			designOldDecision(t, dir, s, chat)
			if goalExists {
				designStatus(t, consolePost(h, "/goal/add", issueSpec), 200, "")
			}
			s = designReopen(t, dir, s)
			stored, turns := designDecisionChat(t, s, chat)
			if stored.RegisteringRevision == nil || turns[1].Answer != "Goal 등록을 처리하고 있습니다." {
				t.Fatal(stored, turns)
			}
			h = designFresh(dir, s)
			// Deletion confirmation cleanup must not connect an existing Goal.
			designStatus(t, designPost(h, "/design/send", chat, 0, "초안삭제 r1"), 409, "제안이 없습니다")
			s = designReopen(t, dir, s)
			stored, turns = designDecisionChat(t, s, chat)
			if stored.RegisteringRevision != nil || stored.GoalID != "" || len(turns) != 2 || !strings.Contains(turns[1].Answer, "등록 결과를 확인하지 못했습니다") || !strings.Contains(turns[1].Answer, "Goal 목록") {
				t.Fatal(stored, turns)
			}
			g, err := s.Goal(context.Background(), "g")
			if goalExists {
				if err != nil || g.Design != "Design" {
					t.Fatal(g, err)
				}
			} else if !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal("stale decision registered automatically", g, err)
			}
			designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
		})
	}
}

func testDesignDecisionAPI(t *testing.T) {
	for _, state := range []string{"answered", "absent", "pending", "stopped", "failed", "lost answer", "different run"} {
		t.Run(state, func(t *testing.T) {
			_, s, _, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", state)
			before, turns := designDecisionChat(t, s, chat)
			value := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
			row := value["turns"].([]any)[0].(map[string]any)
			action, exposed := row["draft_action"]
			if exposed != (state == "answered") {
				t.Fatal(state, row)
			}
			if exposed && !reflect.DeepEqual(action, map[string]any{"action": "register", "revision": float64(1), "goal": "g"}) {
				t.Fatal(action)
			}
			after, now := designDecisionChat(t, s, chat)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) || after.RegisteringRevision != nil || after.GoalID != "" || after.Revision != 1 || string(after.Draft) != issueSpec {
				t.Fatal("proposal or API mutated draft", after, now)
			}
			if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal(err)
			}
			if state == "answered" {
				designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"turn":`)
			}
		})
	}
}
