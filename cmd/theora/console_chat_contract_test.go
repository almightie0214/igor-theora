package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleChatActions(t *testing.T) {
	testHome(t)
	_, s, c, h := designConsole(t)
	ctx, at := t.Context(), time.Now()
	c.wakeEngine = func(string, string) {}
	first, err := s.AddDesignChat(ctx, at)
	designOK(t, err)
	checkConsoleChatReservedInput(t, s, h, at)
	chat, turn, run := designConsoleRun(t, s, at)
	designFinished(t, s, turn, run)
	checkConsoleChatCheckpoint(t, s, c, h, chat)
	checkConsoleChatDelete(t, s, h, first)
}

func checkConsoleChatReservedInput(t *testing.T, s *store.Store, h http.Handler, at time.Time) {
	ctx := context.Background()
	for i, prefix := range []string{"newchat"} {
		source, sourceTurn := int64(10+i), int64(20+i)
		text := "전달된 입력"
		chat, turn, err := s.AddTopicChat(ctx, source, sourceTurn, store.DesignTurnInput{Text: text}, at)
		designOK(t, err)
		request := fmt.Sprintf("%s:%d:%d", prefix, source, sourceTurn)
		before := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
		turns := before["turns"].([]any)
		if len(turns) != 1 || turns[0].(map[string]any)["id"] != float64(turn) || turns[0].(map[string]any)["text"] != text || turns[0].(map[string]any)["request_id"] != request {
			t.Fatal(before)
		}
		chatPost(t, h, "/design/send", consoleRow{"chat": chat, "text": text, "mode": "queue", "request_id": request}, 400)
		after := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
		if !reflect.DeepEqual(before, after) {
			t.Fatal("rejected input changed chat", before, after)
		}
	}
}

func checkConsoleChatCheckpoint(t *testing.T, s *store.Store, c *consoleControl, h http.Handler, chat int64) {
	ctx, at := context.Background(), time.Now()
	snapshot, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	turn := turns[0].ID
	// Seed drafts after the completed turn without reviving a removed draft-only writer.
	for i, body := range []string{`{"id":"one","title":"첫 초안","design":"body one","tasks":[]}`, `{"id":"two","title":"둘째 초안","design":"body two","tasks":[]}`} {
		seq := i + 1
		compareSQL(t, compareDB(t, c.home), `INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,updated_at) VALUES(?,?,?,json_extract(?,'$.title'),1,?,?)`, chat, fmt.Sprintf("D-%d", seq), seq, body, body, at.UTC().Format(time.RFC3339))
	}
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	if len(detail["drafts"].([]any)) != 2 {
		t.Fatal(detail)
	}
	for _, key := range []string{"asks", "blocked", "undo"} {
		if _, ok := detail["turns"].([]any)[0].(map[string]any)[key]; ok {
			t.Fatal("removed PC field", key, detail)
		}
	}
	chatPost(t, h, "/design/compact", consoleRow{"chat": chat}, 200)
	_, turns, err = s.DesignChat(ctx, chat)
	designOK(t, err)
	if turns[len(turns)-1].Kind != "compact" {
		t.Fatal(turns)
	}
	// Model summary publication is covered by ChatCheckpoint in core/engine, not here.
	designOK(t, s.CompactDesignChat(ctx, chat, `{"decisions":["keep"]}`, []int64{turn}, snapshot.ContextVersion, at))
	c.now = func() time.Time { return at.Add(time.Second) }
	chatPost(t, h, "/design/reset", consoleRow{"chat": chat}, 200)
	state, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	drafts, err := s.DesignDrafts(ctx, chat)
	designOK(t, err)
	if state.Checkpoint != "" || turns[0].CompactedAt.IsZero() || !turns[1].CompactedAt.IsZero() || len(drafts) != 2 {
		t.Fatal(state, turns, drafts)
	}
}

func checkConsoleChatDelete(t *testing.T, s *store.Store, h http.Handler, chat int64) {
	ctx, at := context.Background(), time.Now()
	d, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "active"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, d.ID, d.EditVersion, run, at)
	designOK(t, err)
	for _, stage := range []string{"claimed", "stopped"} {
		t.Run(stage, func(t *testing.T) {
			if stage == "stopped" {
				chatPost(t, h, "/design/stop", consoleRow{"chat": chat, "turn": d.ID}, 200)
			}
			response := consolePost(h, "/design/delete", fmt.Sprintf(`{"chat":%d}`, chat))
			designStatus(t, response, 409, "")
			var body map[string]any
			designOK(t, json.Unmarshal(response.Body.Bytes(), &body))
			if body["error"] != "작업 중에는 삭제할 수 없습니다. 먼저 중지하세요." {
				t.Fatal(body)
			}
			checkConsoleChatRunning(t, h, chat, true)
		})
	}
	designOK(t, s.FinishRun(ctx, run, "interrupted", "interrupted", "", at))
	checkConsoleChatRunning(t, h, chat, false)
	chatPost(t, h, "/design/delete", consoleRow{"chat": chat}, 200)
	chatPost(t, h, "/design/delete", consoleRow{"chat": chat}, 404)
}

func checkConsoleChatRunning(t *testing.T, h http.Handler, chat int64, running bool) {
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	if row := detail["chat"].(map[string]any); row["running"] != running {
		t.Fatal("detail running", row)
	}
	list := designRead(t, h, "/api/design")
	for _, value := range list["chats"].([]any) {
		row := value.(map[string]any)
		if row["id"] == float64(chat) {
			if row["running"] != running {
				t.Fatal("list running", row)
			}
			return
		}
	}
	t.Fatal("chat missing from list", list)
}

func chatPost(t *testing.T, h http.Handler, path string, body consoleRow, code int) {
	data, err := json.Marshal(body)
	designOK(t, err)
	response := consolePost(h, path, string(data))
	designStatus(t, response, code, "")
	if code == 200 {
		var result struct {
			Warnings []json.RawMessage `json:"warnings"`
		}
		designOK(t, json.Unmarshal(response.Body.Bytes(), &result))
		if len(result.Warnings) > 0 {
			t.Fatal("unexpected label warning", response.Body.String())
		}
	}
}
