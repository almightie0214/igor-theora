package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignUnread(t *testing.T) {
	t.Run("ListAndDetailCounts", caseConsoleDesignUnreadCounts)
	t.Run("ReadRequest", caseConsoleDesignUnreadRead)
	t.Run("ReadBoundaries", caseConsoleDesignUnreadBoundaries)
	t.Run("ReadDOM", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "console_unread_test.mjs", "console_project_route_test.mjs"), "console_unread_test.mjs")
	})
}

// unreadChat stores one answered, one failed and one unfinished turn: the mix
// the list counts as 새 답 and 새 오류.
func unreadChat(t *testing.T, s *store.Store) (chat int64, turns []int64) {
	ctx, at := context.Background(), time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	chat, first, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "first"}, at)
	designOK(t, err)
	designAnswered(t, s, first, false)
	_, second, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "second"}, at)
	designOK(t, err)
	designAnswered(t, s, second, true)
	_, waiting, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "waiting"}, at)
	designOK(t, err)
	return chat, []int64{first, second, waiting}
}

func unreadTelegram(t *testing.T, s *store.Store) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	chat, err := s.TelegramChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 1, "질문", "", "sandbox", nil, at)
	designOK(t, err)
	designAnswered(t, s, turn, false)
	return chat
}

// consoleUnreadList reads the counts of the list row the console draws.
func consoleUnreadList(t *testing.T, h http.Handler, id int64) (answers, errors int64) {
	for _, raw := range designRead(t, h, "/api/design")["chats"].([]any) {
		row := raw.(map[string]any)
		if int64(row["id"].(float64)) == id {
			return int64(row["unread_answers"].(float64)), int64(row["unread_errors"].(float64))
		}
	}
	t.Fatalf("chat %d missing from /api/design", id)
	return 0, 0
}

func caseConsoleDesignUnreadCounts(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat, turns := unreadChat(t, s)
	telegram := unreadTelegram(t, s)
	if answers, errors := consoleUnreadList(t, h, chat); answers != 1 || errors != 1 {
		t.Fatalf("list counts = %d/%d, want 1/1", answers, errors)
	}
	if answers, errors := consoleUnreadList(t, h, telegram); answers != 0 || errors != 0 {
		t.Fatalf("telegram counts = %d/%d, want 0/0", answers, errors)
	}
	// The detail read reports the stored mark and changes nothing.
	rows := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["turns"].([]any)
	if len(rows) != len(turns) {
		t.Fatal(rows)
	}
	for i, raw := range rows {
		row := raw.(map[string]any)
		if unread := row["unread"].(bool); unread != (i < 2) || int64(row["id"].(float64)) != turns[i] {
			t.Fatalf("turn %d unread = %v, want %v", i, unread, i < 2)
		}
	}
	if answers, errors := consoleUnreadList(t, h, chat); answers != 1 || errors != 1 {
		t.Fatalf("detail read changed the counts to %d/%d", answers, errors)
	}
}

func consoleUnreadPost(h http.Handler, body string) *httptest.ResponseRecorder {
	return consolePost(h, "/design/read", body)
}

// consoleUnreadRead posts one read request and returns the count the console's
// read handler reported.
func consoleUnreadRead(t *testing.T, h http.Handler, chat int64, turns []int64) int64 {
	data, err := json.Marshal(map[string]any{"chat": chat, "turns": turns})
	designOK(t, err)
	r := consoleUnreadPost(h, string(data))
	designStatus(t, r, 200, "")
	var value struct{ Chat, Read int64 }
	designOK(t, json.Unmarshal(r.Body.Bytes(), &value))
	if value.Chat != chat {
		t.Fatalf("read reply chat = %d, want %d", value.Chat, chat)
	}
	return value.Read
}

func caseConsoleDesignUnreadRead(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat, turns := unreadChat(t, s)
	foreign, foreignTurns := unreadChat(t, s)
	// Another chat's still-unread turn id names its own chat: the owner keeps
	// its count whether or not the id already read that turn.
	if read := consoleUnreadRead(t, h, foreign, []int64{turns[0]}); read != 0 {
		t.Fatalf("foreign turn read = %d, want 0", read)
	}
	if answers, errors := consoleUnreadList(t, h, chat); answers != 1 || errors != 1 {
		t.Fatalf("another chat's request changed this chat: %d/%d", answers, errors)
	}
	if answers, errors := consoleUnreadList(t, h, foreign); answers != 1 || errors != 1 {
		t.Fatalf("foreign counts before its own read = %d/%d, want 1/1", answers, errors)
	}
	if read := consoleUnreadRead(t, h, chat, []int64{turns[0], turns[1]}); read != 2 {
		t.Fatalf("first own read = %d, want 2", read)
	}
	if answers, errors := consoleUnreadList(t, h, chat); answers != 0 || errors != 0 {
		t.Fatalf("counts after read = %d/%d, want 0/0", answers, errors)
	}
	if read := consoleUnreadRead(t, h, chat, []int64{turns[0], turns[1]}); read != 0 {
		t.Fatalf("repeated read = %d, want 0", read)
	}
	if answers, errors := consoleUnreadList(t, h, foreign); answers != 1 || errors != 1 {
		t.Fatalf("the owner's read changed the other chat: %d/%d", answers, errors)
	}
	if read := consoleUnreadRead(t, h, foreign, []int64{foreignTurns[1]}); read != 1 {
		t.Fatalf("foreign error read = %d, want 1", read)
	}
}

func caseConsoleDesignUnreadBoundaries(t *testing.T) {
	_, s, _, h := writeConsole(t)
	chat, turns := unreadChat(t, s)
	for _, body := range []string{
		fmt.Sprintf(`{"chat":%d,"turns":[%d],"extra":1}`, chat, turns[0]),
		fmt.Sprintf(`{"chat":0,"turns":[%d]}`, turns[0]),
		fmt.Sprintf(`{"chat":%d,"turns":[]}`, chat),
		fmt.Sprintf(`{"chat":%d}`, chat),
		fmt.Sprintf(`{"chat":%d,"turns":[%d]}`, chat, -turns[0]),
		fmt.Sprintf(`{"chat":%d,"turns":[0]}`, chat),
		`not json`,
	} {
		designStatus(t, consoleUnreadPost(h, body), 400, "")
	}
	designStatus(t, consoleUnreadPost(h, fmt.Sprintf(`{"chat":%d,"turns":[%d]}`, chat+1000, turns[0])), 404, "찾을 수 없습니다")
	if answers, errors := consoleUnreadList(t, h, chat); answers != 1 || errors != 1 {
		t.Fatalf("rejected reads changed the counts to %d/%d", answers, errors)
	}
}
