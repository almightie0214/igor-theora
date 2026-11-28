package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignListSummary(t *testing.T) {
	testHome(t)
	dir, s, _, h := assistantConsole(t)
	ctx, at := t.Context(), time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	chat, turn, run := assistantConsoleAsk(t, s, at)
	_, _, err := s.SaveDesignTurnDraft(ctx, chat, turn, "", []byte(issueSpec), at)
	designOK(t, err)
	for seq := int64(2); seq <= 4; seq++ {
		assistantNote(t, s, run, map[string]any{"assistant_ask": store.AssistantAsk{Seq: seq, At: at, Kind: "write", Path: "notes.txt"}}, at)
	}
	for i, decision := range []string{"allow", "deny", "closed"} {
		by := "human"
		if decision == "closed" {
			by = "engine"
		}
		_, err := s.DecideAssistantAsk(ctx, run, int64(i+1), decision, by, at)
		designOK(t, err)
	}
	// A continued designer run is projected on each referencing turn in detail, but counted once in a list.
	compareSQL(t, compareDB(t, dir), `INSERT INTO design_turns(chat_id,text,created_at,run_id,answer,delivery) VALUES(?,'prior',?,?,'done','done')`, chat, at.Format(time.RFC3339), run)
	empty, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	choiceChat, choiceTurn := seedConsoleSummaryChoice(t, s, at)
	list := designRead(t, h, "/api/design")
	if list["partial"] != false || len(list["chats"].([]any)) != 3 {
		t.Fatal(list)
	}
	checkConsoleSummaryRow(t, list, chat, true, 1, 0)
	checkConsoleSummaryRow(t, list, empty, false, 0, 0)
	checkConsoleSummaryRow(t, list, choiceChat, false, 0, choiceTurn)
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	checkConsoleSummaryDetail(t, detail, 1)
	if len(detail["drafts"].([]any)) != 1 {
		t.Fatal("list draft summary differs from detail", detail)
	}
	choice := designRead(t, h, fmt.Sprintf("/api/design/%d", choiceChat))
	if choice["chat"].(map[string]any)["pending_choice"] != float64(choiceTurn) {
		t.Fatal(choice)
	}
	checkConsoleSummaryDetail(t, choice, 0)
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", at))
	checkConsoleSummaryRow(t, designRead(t, h, "/api/design"), chat, true, 0, 0)
	checkConsoleSummaryDetail(t, designRead(t, h, fmt.Sprintf("/api/design/%d", chat)), 0)
	checkConsoleSummaryStream(t, h, chat, turn, run)
}

func seedConsoleSummaryChoice(t *testing.T, s *store.Store, at time.Time) (int64, int64) {
	t.Helper()
	ctx := t.Context()
	d, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "choose", AcceptsChoices: true}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, d.ChatID, d.ID, 0, run, at)
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"Choose","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"recommended":"a"}]}`)
	designOK(t, s.AnswerDesignTurn(ctx, d.ID, run, "choose", store.DesignTurnMeta{Decision: card}, at))
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", at))
	return d.ChatID, d.ID
}

func checkConsoleSummaryRow(t *testing.T, list map[string]any, chat int64, draft bool, asks, choice int64) {
	t.Helper()
	for _, raw := range list["chats"].([]any) {
		row := raw.(map[string]any)
		if row["id"] == float64(chat) {
			if row["has_draft"] != draft || row["asks"] != float64(asks) || row["pending_choice"] != float64(choice) {
				t.Fatalf("list summary=%v want draft=%t asks=%d choice=%d", row, draft, asks, choice)
			}
			return
		}
	}
	t.Fatalf("missing chat %d: %v", chat, list)
}

func checkConsoleSummaryDetail(t *testing.T, detail map[string]any, want int) {
	t.Helper()
	chat := detail["chat"].(map[string]any)
	checkConsoleSummaryBoundary(t, chat)
	pending := map[string]bool{}
	for _, raw := range detail["turns"].([]any) {
		row := raw.(map[string]any)
		for _, rawAsk := range row["asks"].([]any) {
			ask := rawAsk.(map[string]any)
			if ask["status"] == "pending" {
				seq := ask["request"].(map[string]any)["seq"]
				pending[fmt.Sprint(ask["run"], "/", seq)] = true
			}
		}
	}
	if len(pending) != want {
		t.Fatalf("detail pending=%v want=%d", pending, want)
	}
}

func checkConsoleSummaryBoundary(t *testing.T, chat map[string]any) {
	t.Helper()
	for _, key := range []string{"has_draft", "asks"} {
		if _, ok := chat[key]; ok {
			t.Fatalf("list-only %s leaked into chat: %v", key, chat)
		}
	}
}

func checkConsoleSummaryStream(t *testing.T, h http.Handler, chat, turn, run int64) {
	t.Helper()
	path := fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", chat, turn, run)
	server := httptest.NewServer(h)
	defer server.Close()
	req, err := http.NewRequestWithContext(contractContext(t), "GET", server.URL+path, nil)
	designOK(t, err)
	req.Host = "localhost:1234"
	response, err := server.Client().Do(req)
	designOK(t, err)
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	event := designNextEvent(t, bufio.NewScanner(response.Body))
	if event.event != "terminal" {
		t.Fatal(event)
	}
	var data map[string]any
	designOK(t, json.Unmarshal([]byte(event.raw), &data))
	checkConsoleSummaryBoundary(t, data["chat"].(map[string]any))
	if data["chat"].(map[string]any)["pending_choice"] != float64(0) || len(data["turns"].([]any)) != 2 {
		t.Fatal(data)
	}
}

func TestConsoleDesignSummarySources(t *testing.T) {
	testHome(t)
	a, sa := executionTestProject(t)
	b, sb := executionTestProject(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	at := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	chat, _, _ := assistantConsoleAsk(t, sa, at)
	other := designDraft(t, sb, issueSpec)
	h := designFresh(a, sa)
	list := designRead(t, h, "/api/design")
	if list["partial"] != false || len(list["chats"].([]any)) != 2 {
		t.Fatal(list)
	}
	sources := consoleProjectSources(a).Sources
	want := map[string][]any{
		sources[0].ID: {float64(chat), false, float64(1)},
		sources[1].ID: {float64(other), true, float64(0)},
	}
	for _, raw := range list["chats"].([]any) {
		row := raw.(map[string]any)
		compareEqual(t, []any{row["id"], row["has_draft"], row["asks"]}, want[row["project"].(string)])
	}
	compareSQL(t, compareDB(t, b), `DROP TABLE events`)
	list = designRead(t, h, "/api/design")
	if list["partial"] != true || len(list["chats"].([]any)) != 1 {
		t.Fatal("source failure became an empty success", list)
	}
	checkConsoleSummaryRow(t, list, chat, false, 1, 0)
	projects := list["projects"].([]any)
	if projects[1].(map[string]any)["error"] == nil || projects[1].(map[string]any)["error"] == "" {
		t.Fatal("source read error lost", list)
	}
	if projects[0].(map[string]any)["error"] != nil {
		t.Fatal("healthy source marked failed", list)
	}
}
