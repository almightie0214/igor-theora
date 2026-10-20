package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/gate"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleChatActions(t *testing.T) {
	_, s, c, h := assistantConsole(t)
	ctx, at := context.Background(), time.Now()
	c.wakeSettings = func(string) {}
	labels := map[string]bool{}
	c.labelLow = func(path string) error { labels[path] = true; return gate.LabelLow(path) }
	c.unlabelLow = func(path string) error { delete(labels, path); return gate.UnlabelLow(path) }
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
	checkConsoleChatDelete(t, s, h, first)
}

func checkConsoleChatDefaults(t *testing.T, s *store.Store, c *consoleControl, h http.Handler, folder string, labels map[string]bool) {
	ctx := context.Background()
	// Settings defaults join the label set even before any chat uses them.
	path := filepath.Join(c.project, ".theora", "config", "theora.json")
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
	root, err := os.OpenRoot(latest.Folders[0])
	designOK(t, err)
	defer root.Close()
	designOK(t, root.WriteFile("from-chat.txt", []byte("sandbox write"), 0600))
	if string(mcpBytes(t, filepath.Join(folder, "from-chat.txt"))) != "sandbox write" {
		t.Fatal("new chat scope write failed")
	}
	cfg, err := config.Load(path)
	designOK(t, err)
	if cfg.Assistant == nil || cfg.Assistant.Name != "나래" {
		t.Fatal(cfg.Assistant)
	}
	checkConsoleChatCheckpoint(t, s, c, h, latest.ID)
}

func checkConsoleChatCheckpoint(t *testing.T, s *store.Store, c *consoleControl, h http.Handler, chat int64) {
	ctx, at := context.Background(), time.Now()
	_, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	turn := turns[0].ID
	designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "answer", store.DesignTurnMeta{}, at))
	_, err = s.PutDesignDraft(ctx, chat, "one", []byte(`{"id":"one","title":"첫 초안","design":"body one","tasks":[]}`), at)
	designOK(t, err)
	_, err = s.PutDesignDraft(ctx, chat, "two", []byte(`{"id":"two","title":"둘째 초안","design":"body two","tasks":[]}`), at)
	designOK(t, err)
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
	// The console schedules the same compact job consumed by the checkpoint engine;
	// model summary publication is covered by ChatCheckpoint in core/engine.
	designOK(t, s.CompactDesignChat(ctx, chat, `{"decisions":["keep"]}`, []int64{turn}, true, at))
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
	chatPost(t, h, "/design/delete", consoleRow{"chat": chat}, 409)
	designOK(t, s.AnswerDesignTurn(ctx, d.ID, run, "done", store.DesignTurnMeta{}, at))
	chatPost(t, h, "/design/delete", consoleRow{"chat": chat}, 200)
	chatPost(t, h, "/design/delete", consoleRow{"chat": chat}, 404)
}

func chatPost(t *testing.T, h http.Handler, path string, body consoleRow, code int) {
	data, err := json.Marshal(body)
	designOK(t, err)
	designStatus(t, consolePost(h, path, string(data)), code, "")
}
