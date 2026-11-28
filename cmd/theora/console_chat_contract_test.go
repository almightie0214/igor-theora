package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleChatActions(t *testing.T) {
	testHome(t)
	_, s, c, h := assistantConsole(t)
	ctx, at := context.Background(), time.Now()
	c.wakeEngine = func(string, string) {}
	labels := map[string]bool{}
	// The OS label boundary is fake; chatPost still requires no label warnings.
	c.labelLow = func(path string) error { labels[path] = true; return nil }
	c.unlabelLow = func(path string) error { delete(labels, path); return nil }
	first, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	second, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	folder := t.TempDir()
	for _, bad := range []consoleRow{{"mode": "bad"}, {"mode": "sandbox", "folders": []string{"relative"}}, {"mode": "sandbox", "folders": []string{folder, folder}}, {"mode": "sandbox", "folders": []string{filepath.Join(folder, "absent")}}} {
		bad["chat"] = first
		chatPost(t, h, "/design/scope", bad, 400)
		chat, _, err := s.DesignChat(ctx, first)
		if err != nil || chat.Mode != "sandbox" || len(chat.Folders) != 0 || len(labels) != 0 {
			t.Fatal(chat, labels, err)
		}
	}
	for _, id := range []int64{first, second} {
		chatPost(t, h, "/design/scope", consoleRow{"chat": id, "mode": "sandbox", "folders": []string{folder}}, 200)
	}
	if !labels[folder] {
		t.Fatal("scope did not label folder")
	}
	chatPost(t, h, "/design/scope", consoleRow{"chat": first, "mode": "sandbox", "folders": []string{}}, 200)
	if !labels[folder] {
		t.Fatal("one chat removed another's label")
	}
	chatPost(t, h, "/design/scope", consoleRow{"chat": second, "mode": "sandbox", "folders": []string{}}, 200)
	if labels[folder] {
		t.Fatal("scope removal kept an unused label")
	}
	chatPost(t, h, "/design/scope", consoleRow{"chat": second, "mode": "sandbox", "folders": []string{folder}}, 200)
	chatPost(t, h, "/design/delete", consoleRow{"chat": second}, 200)
	if labels[folder] {
		t.Fatal("unused folder stayed labeled")
	}
	checkConsoleChatDefaults(t, s, c, h, folder, labels)
	checkConsoleChatReservedInput(t, s, h, at)
	checkConsoleChatDelete(t, s, h, first)
}

func checkConsoleChatReservedInput(t *testing.T, s *store.Store, h http.Handler, at time.Time) {
	ctx := context.Background()
	for i, prefix := range []string{"newchat", "carried"} {
		source, sourceTurn := int64(10+i), int64(20+i)
		text := "전달된 입력"
		chat, turn, err := s.AddTopicChat(ctx, source, sourceTurn, i == 1, store.DesignTurnInput{Text: text, ScopeMode: "sandbox"}, at)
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

func checkConsoleChatDefaults(t *testing.T, s *store.Store, c *consoleControl, h http.Handler, folder string, labels map[string]bool) {
	ctx := context.Background()
	path := settingsFileIn("theora.json")
	before := mcpBytes(t, path)
	designStatus(t, consolePost(h, "/settings/assistant", `{"enabled":false}`), 400, "")
	if !reflect.DeepEqual(before, mcpBytes(t, path)) {
		t.Fatal("enable flag changed config")
	}
	chatPost(t, h, "/settings/assistant", consoleRow{"name": "나래", "mode": "sandbox", "folders": []string{folder}, "detect_threshold": 0.8}, 200)
	if !labels[folder] {
		t.Fatal("unused default folder not labeled")
	}
	chatPost(t, h, "/design/send", consoleRow{"chat": 0, "text": "new chat"}, 200)
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	latest := chats[0]
	if latest.Mode != "sandbox" || !reflect.DeepEqual(latest.Folders, []string{folder}) {
		t.Fatal(chats)
	}
	// Defaults can change after admission; execution must consume this chat's range.
	chatPost(t, h, "/settings/assistant", consoleRow{"name": "나래", "mode": "sandbox", "folders": []string{t.TempDir()}, "detect_threshold": 0.8}, 200)
	checkConsoleChatWrite(t, s, h, c.home, latest.ID, folder)
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	designOK(t, err)
	if cfg.Assistant == nil || cfg.Assistant.Name != "나래" {
		t.Fatal(cfg.Assistant)
	}
	checkConsoleChatCheckpoint(t, s, c, h, latest.ID)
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
	row := detail["chat"].(map[string]any)
	if row["mode"] != "sandbox" || len(row["folders"].([]any)) != 1 || len(detail["drafts"].([]any)) != 2 {
		t.Fatal(detail)
	}
	for _, key := range []string{"asks", "blocked", "undo"} {
		if _, ok := detail["turns"].([]any)[0].(map[string]any)[key]; !ok {
			t.Fatal("missing", key, detail)
		}
	}
	chatPost(t, h, "/design/compact", consoleRow{"chat": chat}, 200)
	_, turns, err = s.DesignChat(ctx, chat)
	designOK(t, err)
	if turns[len(turns)-1].Kind != "compact" {
		t.Fatal(turns)
	}
	// Model summary publication is covered by ChatCheckpoint in core/engine, not here.
	designOK(t, s.CompactDesignChat(ctx, chat, `{"decisions":["keep"]}`, []int64{turn}, true, snapshot.ContextVersion, at))
	c.now = func() time.Time { return at.Add(time.Second) }
	chatPost(t, h, "/design/reset", consoleRow{"chat": chat}, 200)
	state, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	drafts, err := s.DesignDrafts(ctx, chat)
	designOK(t, err)
	if state.Checkpoint != "" || state.CheckpointTainted || turns[0].CompactedAt.IsZero() || !turns[1].CompactedAt.IsZero() || len(drafts) != 2 {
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
