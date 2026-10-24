package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestHandoverChat(t *testing.T) {
	testHome(t)
	for _, configured := range []bool{false, true} {
		t.Run(fmt.Sprintf("lifetime configured=%t", configured), func(t *testing.T) {
			handoverChatLifetime(t, configured)
		})
	}
	for _, state := range []string{"no maestro", "limit", "running", "reply", "closed", "not blocked"} {
		t.Run(state, func(t *testing.T) { handoverChatAbsent(t, state) })
	}
	t.Run("failed admission is atomic", handoverChatAdmission)
	for _, state := range []string{"new Maestro running", "new Maestro reply", "new escalate", "answered", "new block and limit", "closed"} {
		t.Run("expired before admission/"+state, func(t *testing.T) { handoverChatExpired(t, state) })
	}
}

func handoverChatLifetime(t *testing.T, configured bool) {
	dir, s := projectStore(t)
	ctx := contractContext(t)
	defaults := config.DefaultAssistant()
	if configured {
		writeTestFile(t, settingsPath(), designRoomConfig)
		writeTestFile(t, settingsFileIn("design-model.json"), designSecondPick)
		defaults.Mode, defaults.Folders = "unrestricted", []string{t.TempDir()}
		designOK(t, config.SaveAssistantSettings(settingsPath(), "", defaults.Mode, defaults.Folders, defaults.DetectThreshold, nil))
	}
	model, _, err := designInitialModel(dir)
	designOK(t, err)
	b := newTelegram(ctx, dir, testWakeAddress(t), "", newConsoleSignals())
	defer b.cancel()
	_, _ = telegramAsked(t, s)
	run := seedRun(t, s, "maestro", 1)
	reason := "첫 줄\n" + strings.Repeat("사유 전문\n", 1000) + "마지막 줄"
	result, err := json.Marshal(map[string]string{"action": "escalate", "reason": reason})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", string(result), store.Usage{}, time.Now()))
	before, err := s.Events(ctx, run)
	designOK(t, err)
	designOK(t, b.checkNotices(ctx, s))
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 {
		t.Fatal(chats)
	}
	chat := chats[0].ID
	handoverChatContents(t, s, chat, defaults, model, reason, run)
	_, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	key := fmt.Sprintf("handover:g/t:%d", run)
	handoverChatRecord(t, dir, key, turns[0].ID)
	designOK(t, b.checkNotices(ctx, s))
	fresh, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer fresh.Close()
	freshBot := newTelegram(ctx, dir, b.wake, "", newConsoleSignals())
	defer freshBot.cancel()
	designOK(t, freshBot.checkNotices(ctx, fresh))
	chats, err = fresh.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 {
		t.Fatal(chats)
	}
	after, err := s.Events(ctx, run)
	designOK(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("chat admission changed Maestro events", before, after)
	}
	designOK(t, s.DeleteDesignChat(ctx, chat))
	designOK(t, freshBot.checkNotices(ctx, fresh))
	chats, err = s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 0 {
		t.Fatal("deleted handover reopened", chats)
	}
	telegramEscalate(t, s)
	designOK(t, b.checkNotices(ctx, s))
	chats, err = s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || chats[0].ID == chat {
		t.Fatal("new escalate did not open a new chat", chats)
	}
	telegramEscalate(t, s)
	designOK(t, b.checkNotices(ctx, s))
	chats, err = s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 2 {
		t.Fatal("new escalate reused an existing handover chat", chats)
	}
}

func handoverChatContents(t *testing.T, s *store.Store, chat int64, defaults *config.Assistant, model, reason string, run int64) {
	ctx := contractContext(t)
	room, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Title != "T-5 넘김 분석" || room.Kind != "" || room.Mode != defaults.Mode || !reflect.DeepEqual(room.Folders, defaults.Folders) || room.Model != model {
		t.Fatal(room, model, defaults)
	}
	const text = "T-5 넘김 분석\n첨부의 넘김을 분석해 원인과 Maestro에게 보낼 지시 답안을 쓰고, 보내지는 말고 사람의 답을 기다린다."
	if len(turns) != 1 || turns[0].Text != text || turns[0].AcceptsChoices || turns[0].Model != model {
		t.Fatal(turns)
	}
	files, err := s.DesignAttachments(ctx, room.ID)
	designOK(t, err)
	if len(files) != 1 || files[0].Name != "handover.md" || files[0].Mime != "text/plain" {
		t.Fatal(files)
	}
	for _, want := range []string{"T-5 | task", "g/t", "needs_input: 어느 쪽?\n질문 원문", reason, fmt.Sprintf("Maestro run: %d", run)} {
		if !strings.Contains(string(files[0].Data), want) {
			t.Fatalf("attachment lacks %q", want)
		}
	}
}

func handoverChatRecord(t *testing.T, dir, key string, turn int64) {
	ctx := contractContext(t)
	// Inspect the durable marker without adding a production query API.
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var count, chat, message int64
	designOK(t, db.QueryRowContext(ctx, `SELECT count(*),chat_id,message_id FROM telegram_messages WHERE key=?`, key).Scan(&count, &chat, &message))
	if count != 1 || chat != 0 || message != 0 {
		t.Fatal(count, chat, message)
	}
	var request string
	designOK(t, db.QueryRowContext(ctx, `SELECT request_id FROM design_turns WHERE id=?`, turn).Scan(&request))
	if request != key {
		t.Fatal(request, key)
	}
}

func handoverChatAbsent(t *testing.T, state string) {
	dir, s := projectStore(t)
	ctx := contractContext(t)
	ref, blocking := telegramAsked(t, s)
	switch state {
	case "limit":
		designOK(t, s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()))
	case "running", "reply":
		telegramEscalate(t, s)
		id := seedRun(t, s, "maestro", 2)
		if state == "reply" {
			designOK(t, s.FinishRun(ctx, id, "succeeded", "", `{"action":"reply","text":"done"}`, store.Usage{}, time.Now()))
		}
	case "closed":
		telegramEscalate(t, s)
		_, err := s.CloseGoal(ctx, "g", "closed", "human")
		designOK(t, err)
	case "not blocked":
		telegramEscalate(t, s)
		transitionTask(t, s, ref, graph.Event{Kind: graph.Answer})
	}
	b := newTelegram(ctx, dir, testWakeAddress(t), "", newConsoleSignals())
	defer b.cancel()
	designOK(t, b.checkNotices(ctx, s))
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 0 {
		t.Fatal(chats)
	}
}

func handoverChatAdmission(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := contractContext(t)
	model, _, err := designInitialModel(dir)
	designOK(t, err)
	ref, _ := telegramAsked(t, s)
	run := telegramEscalate(t, s)
	key := fmt.Sprintf("handover:g/t:%d", run)
	file := store.DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte{0}}
	_, err = s.AddHandoverChat(ctx, ref, run, key, "T-5 넘김 분석", file, model, "sandbox", nil, time.Now())
	if err == nil {
		t.Fatal("invalid attachment accepted")
	}
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	found, err := s.HasTelegramMessage(ctx, key)
	designOK(t, err)
	if len(chats) != 0 || found {
		t.Fatal("failed admission left chat or marker", chats, found)
	}
	file.Data = []byte("complete reason")
	id, err := s.AddHandoverChat(ctx, ref, run, key, "T-5 넘김 분석", file, model, "sandbox", nil, time.Now())
	designOK(t, err)
	if id == 0 {
		t.Fatal("valid retry did not open chat")
	}
}

func handoverChatExpired(t *testing.T, state string) {
	dir, s := projectStore(t)
	ctx := contractContext(t)
	ref, _ := telegramAsked(t, s)
	run := telegramEscalate(t, s)
	task, err := s.Task(ctx, ref)
	designOK(t, err)
	// Drive the watcher's lookup and writer admission synchronously, with a committed change between them.
	candidate, err := engine.TaskHandover(ctx, s, task)
	designOK(t, err)
	if candidate != run {
		t.Fatal("fixture lacks a current handover", candidate, run)
	}
	key := fmt.Sprintf("handover:g/t:%d", candidate)
	model, _, err := designInitialModel(dir)
	designOK(t, err)
	handoverChatChange(t, s, ref, state)
	notices, err := s.MaestroNotices(ctx, ref.GoalID)
	designOK(t, err)
	if state == "new block and limit" && (len(notices) != 1 || !notices[0].Limit) {
		t.Fatal("fixture lacks the new limit notice", notices)
	}
	events, err := s.Events(ctx, run)
	designOK(t, err)
	file := store.DesignAttachment{Name: "handover.md", Mime: "text/plain", Data: []byte("stale question and reason")}
	id, err := s.AddHandoverChat(ctx, ref, candidate, key, "T-5 넘김 분석\n"+handoverRequest, file, model, "sandbox", nil, time.Now())
	designOK(t, err)
	if id != 0 {
		t.Fatal("expired handover opened a chat", id)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var chats, turns, records int
	designOK(t, db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM design_chats), (SELECT count(*) FROM design_turns), (SELECT count(*) FROM telegram_messages WHERE key=?)`, key).Scan(&chats, &turns, &records))
	if chats != 0 || turns != 0 || records != 0 {
		t.Fatal("expired admission left rows", chats, turns, records)
	}
	afterNotices, err := s.MaestroNotices(ctx, ref.GoalID)
	designOK(t, err)
	afterEvents, err := s.Events(ctx, run)
	designOK(t, err)
	if !reflect.DeepEqual(notices, afterNotices) || !reflect.DeepEqual(events, afterEvents) {
		t.Fatal("expired admission changed Maestro notices or events", notices, afterNotices, events, afterEvents)
	}
}

func handoverChatChange(t *testing.T, s *store.Store, ref graph.TaskRef, state string) {
	ctx := contractContext(t)
	switch state {
	case "new Maestro running", "new Maestro reply":
		id := seedRun(t, s, "maestro", 2)
		if state == "new Maestro reply" {
			designOK(t, s.FinishRun(ctx, id, "succeeded", "", `{"action":"reply","text":"done"}`, store.Usage{}, time.Now()))
		}
	case "new escalate":
		telegramEscalate(t, s)
	case "answered", "new block and limit":
		designOK(t, s.Answer(ctx, ref, "A로 진행", "human"))
		if state == "new block and limit" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			id := seedRun(t, s, "implement", 2)
			designOK(t, s.FinishRun(ctx, id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()))
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "새 질문", MaxAttempts: 1})
			designOK(t, s.AppendEvent(ctx, id, "note", `{"maestro":"limit reached"}`, time.Now()))
		}
	case "closed":
		_, err := s.CloseGoal(ctx, ref.GoalID, "closed", "human")
		designOK(t, err)
	}
}
