package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"os"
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
			if _, err := s.Goal(context.Background(), "G-1"); !errors.Is(err, store.ErrGoalNotFound) {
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

func testConsoleDesignRegisterCard(t *testing.T) {
	for _, scenario := range []string{"register", "missing gate", "not ready"} {
		t.Run(scenario, func(t *testing.T) {
			testHome(t)
			dir, s, _, h := writeConsole(t)
			card := []byte(`{"kind":"register","questions":[{"title":"D-1 초안을 등록할까요?","options":[{"id":"go","label":"등록"},{"id":"later","label":"아직"}],"recommended":"go"}]}`)
			chat := consoleReadyDesignDecision(t, s, card)
			state, _ := designDecisionChat(t, s, chat)
			source := state.PendingChoiceID
			if source == 0 {
				t.Fatal("review did not leave a pending card", state)
			}
			inbox := consoleInboxOf(t, s, dir)
			if len(inbox) != 1 || inbox[0]["kind"] != "design_ready" {
				t.Fatal("ready fixture", inbox)
			}
			code, message := 200, ""
			switch scenario {
			case "missing gate":
				writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["theora-missing-gate-cmd"]]}`)
				code, message = 400, "theora-missing-gate-cmd"
			case "not ready":
				compareSQL(t, compareDB(t, dir), `UPDATE design_drafts SET revision=revision+1 WHERE chat_id=? AND id='D-1'`, chat)
				code, message = 409, "등록 준비가 된 판본이 아닙니다. 대화를 다시 확인하세요."
			}
			before, turnsBefore := designDecisionChat(t, s, chat)
			body := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"register-card","accepts_choices":true,"answers":[{"option_id":"go"}]}`, chat, source)
			designStatus(t, consolePost(h, "/design/choice/answer", body), code, message)
			if code != 200 {
				consoleRegisterCardRefused(t, s, before, turnsBefore)
				if scenario == "missing gate" {
					designOK(t, os.Remove(filepath.Join(dir, "theora.gate.json")))
					designStatus(t, consolePost(h, "/design/choice/answer", body), 200, "")
					assertDesignGoal(t, s, issueSpec)
				}
				return
			}
			assertDesignGoal(t, s, issueSpec)
			if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
				t.Fatal("registered design remains in inbox", inbox)
			}
			state, turns := designDecisionChat(t, s, chat)
			if state.Pending || state.PendingChoiceID != 0 || len(turns) != len(turnsBefore)+1 || !turns[len(turns)-1].Complete() || turns[len(turns)-1].RunID != 0 {
				t.Fatal("registration reply requires a model turn", state, turns)
			}
		})
	}
}

func consoleRegisterCardRefused(t *testing.T, s *store.Store, before store.DesignChat, turnsBefore []store.DesignTurn) {
	t.Helper()
	after, turnsAfter := designDecisionChat(t, s, before.ID)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turnsAfter) || after.PendingChoiceID != before.PendingChoiceID {
		t.Fatal("refusal changed pending card", after, turnsAfter)
	}
	if _, err := s.Goal(t.Context(), "G-1"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal("refusal registered Goal", err)
	}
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
	if err == nil {
		_, err = db.Exec(`UPDATE design_chats SET registering_revision=1 WHERE id=?`, chat)
	}
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

func designProposed(t *testing.T, s *store.Store, card, action, state string) int64 {
	return designProposedInput(t, s, card, action, state, false)
}

func designProposedInput(t *testing.T, s *store.Store, card, action, state string, acceptsChoices bool) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "proposal request", AcceptsChoices: acceptsChoices, Attachments: []store.DesignAttachment{{Name: "notes.txt", Mime: "text/plain", Data: []byte("keep these notes")}}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SaveDesignTurnDraft(ctx, chat, turn, "", []byte(card), at); err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"action":"reply","text":"proposal","draft_action":{"action":%q,"revision":1,"draft":"D-1"}}`, action)
	if state == "absent" {
		result = `{"action":"reply","text":"ordinary answer"}`
	}
	if _, err := s.ClaimDesignQueue(ctx, chat, turn, 0, run, at); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, run, "succeeded", "", result, at); err != nil {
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
		if err := s.FinishRun(ctx, other, "succeeded", "", `{}`, at); err != nil {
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
