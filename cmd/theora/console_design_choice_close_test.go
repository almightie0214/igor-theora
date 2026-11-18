package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleDesignChoiceClose(t *testing.T) {
	testHome(t)
	a, sa, c, h := writeConsole(t)
	b, sb := projectStore(t)
	home, err := os.UserHomeDir()
	designOK(t, err)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	id := consoleProjectSources(a).Sources[1].ID
	ctx := contractContext(t)
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return at }
	question := func(s *store.Store) store.DesignDelivery {
		q, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "ask", AcceptsChoices: true}, at)
		designOK(t, err)
		card := json.RawMessage(`{"questions":[{"title":"방향","options":[{"id":"a","label":"수정"}]}]}`)
		designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, at))
		return q
	}
	local, q := question(sa), question(sb)
	if local.ChatID != q.ChatID || local.ID != q.ID {
		t.Fatal("source fixtures must have colliding identities", local, q)
	}
	wakes := []string{}
	c.wakeEngine = func(project, _ string) { wakes = append(wakes, project) }
	path := "/design/choice/close?project=" + id
	body := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d}`, q.ChatID, q.ID)
	for _, tc := range []struct {
		name, body string
		code       int
	}{
		{"unknown field", strings.TrimSuffix(body, "}") + `,"extra":true}`, 400},
		{"zero chat", fmt.Sprintf(`{"chat":0,"source_turn_id":%d}`, q.ID), 400},
		{"zero source", fmt.Sprintf(`{"chat":%d,"source_turn_id":0}`, q.ChatID), 400},
		{"body limit", body + strings.Repeat(" ", 64*1024), 400},
		{"missing chat", fmt.Sprintf(`{"chat":99999,"source_turn_id":%d}`, q.ID), 404},
		{"missing card", fmt.Sprintf(`{"chat":%d,"source_turn_id":99999}`, q.ChatID), 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			designStatus(t, consolePost(h, path, tc.body), tc.code, "")
		})
	}
	before := designRead(t, h, fmt.Sprintf("/api/design/%d?project=%s", q.ChatID, id))
	if before["chat"].(map[string]any)["pending_choice"] != float64(q.ID) || len(wakes) != 0 {
		t.Fatal("refused close changed the card or woke engine", before, wakes)
	}
	t.Run("waiting status", func(t *testing.T) {
		if before["chat"].(map[string]any)["status"] != "답을 선택하세요" {
			t.Fatal("an open card is waiting for a choice, not an answer in progress", before)
		}
		for _, value := range designRead(t, h, "/api/design")["chats"].([]any) {
			row := value.(map[string]any)
			if row["id"] == float64(q.ChatID) && row["project"] == id {
				if row["pending_choice"] != float64(q.ID) || row["status"] != "답을 선택하세요" {
					t.Fatal("list lost the open card or marked it as answering", row)
				}
				return
			}
		}
		t.Fatal("open card missing from list")
	})
	designStatus(t, consolePost(h, path, body), 200, "")
	if len(wakes) != 1 || wakes[0] != b {
		t.Fatal("close must wake only the target project once", wakes)
	}
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d?project=%s", q.ChatID, id))
	turn := detail["turns"].([]any)[0].(map[string]any)
	if detail["chat"].(map[string]any)["pending_choice"] != float64(0) || turn["choice_closed_at"] != at.Format(time.RFC3339) {
		t.Fatal("closed state missing in detail", detail)
	}
	room, _, err := sa.DesignChat(ctx, local.ChatID)
	designOK(t, err)
	if room.PendingChoiceID != local.ID {
		t.Fatal("closing external card changed the startup project", room)
	}
	answer := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"closed-answer","answers":[{"option_id":"a"}]}`, q.ChatID, q.ID)
	designStatus(t, consolePost(h, "/design/choice/answer?project="+id, answer), 409, "")
	designStatus(t, consolePost(h, "/design/send?project="+id, fmt.Sprintf(`{"chat":%d,"text":"일반 메시지"}`, q.ChatID)), 200, "")
	if len(wakes) != 2 || wakes[1] != b {
		t.Fatal("following send must wake only the target project once", wakes)
	}
	t.Run("snapshot", checkConsoleChoiceSnapshot)
}

func checkConsoleChoiceSnapshot(t *testing.T) {
	for _, outcome := range []string{"close", "answer"} {
		t.Run(outcome, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			writer, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			defer writer.Close()
			ctx := contractContext(t)
			at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
			q, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "ask", AcceptsChoices: true}, at)
			designOK(t, err)
			card := json.RawMessage(`{"questions":[{"title":"방향","options":[{"id":"a","label":"수정"}]}]}`)
			designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, at))
			committed := false
			readChat := func(ctx context.Context, id int64) (store.DesignChat, []store.DesignDelivery, error) {
				chat, deliveries, err := s.DesignChatSnapshot(ctx, id)
				designOK(t, err)
				if outcome == "close" {
					err = writer.CloseDesignChoice(ctx, id, q.ID, at)
				} else {
					_, err = writer.AnswerDesignChoice(ctx, id, q.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "answer"}, at)
				}
				designOK(t, err)
				committed = true
				return chat, deliveries, nil
			}
			path := fmt.Sprintf("/api/design/%d", q.ChatID)
			row, err, code := consoleDesignChat(httptest.NewRequest("GET", path, nil).WithContext(ctx), s, q.ChatID, readChat)
			designOK(t, err)
			if code != 200 || !committed {
				t.Fatal("detail did not consume the snapshot read", code, committed)
			}
			turns := row["turns"].([]consoleRow)
			if row["chat"].(consoleRow)["pending_choice"] != q.ID || len(turns) != 1 || turns[0]["choice_closed_at"] != nil {
				t.Fatal("detail mixed card verdict with later turns", row)
			}
			next := designRead(t, h, path)
			current := next["turns"].([]any)
			if next["chat"].(map[string]any)["pending_choice"] != float64(0) {
				t.Fatal("competing write was not committed", next)
			}
			if outcome == "close" && current[0].(map[string]any)["choice_closed_at"] != at.Format(time.RFC3339) || outcome == "answer" && (len(current) != 2 || current[1].(map[string]any)["kind"] != "answer") {
				t.Fatal("detail did not read the next card state", next)
			}
		})
	}
}
