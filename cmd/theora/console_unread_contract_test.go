package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignUnread(t *testing.T) {
	testHome(t)
	t.Run("ListAndDetailCounts", caseConsoleDesignUnreadCounts)
	t.Run("ReadRequest", caseConsoleDesignUnreadRead)
	t.Run("ReadBoundaries", caseConsoleDesignUnreadBoundaries)
	t.Run("SourceSnapshots", caseConsoleDesignUnreadSources)
	t.Run("ReadDOM", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "console_unread_test.mjs", "console_dom_fixture.mjs"), "console_unread_test.mjs")
	})
}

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

func unreadStoredChat(t *testing.T, s *store.Store, project string) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "질문"}, at)
	designOK(t, err)
	projectionSQL(t, project, fmt.Sprintf(`UPDATE design_chats SET kind='telegram' WHERE id=%d`, chat))
	designAnswered(t, s, turn, false)
	return chat
}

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
	testHome(t)
	project, s, _, h := writeConsole(t)
	chat, turns := unreadChat(t, s)
	stored := unreadStoredChat(t, s, project)
	if answers, errors := consoleUnreadList(t, h, chat); answers != 1 || errors != 1 {
		t.Fatalf("list counts = %d/%d, want 1/1", answers, errors)
	}
	if answers, errors := consoleUnreadList(t, h, stored); answers != 1 || errors != 0 {
		t.Fatalf("stored channel counts = %d/%d, want 1/0", answers, errors)
	}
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

func caseConsoleDesignUnreadSources(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	chatA, _ := unreadChat(t, sa)
	chatB, turnsB := unreadChat(t, sb)
	wantA := map[string]any{fmt.Sprint(chatA): float64(2)}
	wantB := map[string]any{fmt.Sprint(chatB): float64(2)}
	sources := consoleProjectSources(a).Sources
	if len(sources) != 2 || sources[0].Error != "" || sources[1].Error != "" {
		t.Fatal(sources)
	}
	signals := screenSignals(t.Context(), a)
	query := "?project=" + sources[0].ID + "," + sources[1].ID
	events := openScreen(t, signals, a, query)
	checkUnreadBase(t, nextScreen(t, events), sources, []map[string]any{wantA, wantB})
	h := designFresh(a, sa)
	if got := designRead(t, h, "/api/snapshot")["design_unread"]; !reflect.DeepEqual(got, wantA) {
		t.Fatalf("startup snapshot unread = %#v, want %#v", got, wantA)
	}
	body := fmt.Sprintf(`{"chat":%d,"turns":[%d,%d]}`, chatB, turnsB[0], turnsB[1])
	out := projectRequest(h, "POST", "/design/read?project="+sources[1].ID, "application/json", body)
	designStatus(t, out, 200, `"read":2`)
	signals.change(b, []string{"design_turns"})
	rows := screenFind(t, screenBatch(t, events), "rows").data
	if rows["project"] != sources[1].ID || !reflect.DeepEqual(rows["design_unread"], map[string]any{}) {
		t.Fatalf("read push = %#v, want only B with empty unread object", rows)
	}
	again := openScreen(t, signals, a, query)
	checkUnreadBase(t, nextScreen(t, again), sources, []map[string]any{wantA, {}})
	if got := designRead(t, h, "/api/snapshot")["design_unread"]; !reflect.DeepEqual(got, wantA) {
		t.Fatalf("B read changed startup snapshot unread to %#v", got)
	}
}

func checkUnreadBase(t *testing.T, base screenWire, sources []consoleProjectSource, want []map[string]any) {
	if base.event != "base" {
		t.Fatal(base)
	}
	rows := base.data["sources"].([]any)
	if len(rows) != len(sources) {
		t.Fatal(base)
	}
	for i, raw := range rows {
		row := raw.(map[string]any)
		got := row["snapshot"].(map[string]any)["design_unread"]
		if row["project"] != sources[i].ID || !reflect.DeepEqual(got, want[i]) {
			t.Fatalf("source %s base unread = %#v, want %#v", row["project"], got, want[i])
		}
	}
}

func consoleUnreadPost(h http.Handler, body string) *httptest.ResponseRecorder {
	return consolePost(h, "/design/read", body)
}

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
	testHome(t)
	_, s, _, h := writeConsole(t)
	chat, turns := unreadChat(t, s)
	foreign, foreignTurns := unreadChat(t, s)
	// Another chat's turn id names that chat, so this chat's count is unchanged.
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
	testHome(t)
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
