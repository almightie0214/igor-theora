package main

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseTelegramReplyFindsProject(t *testing.T) {
	for _, kind := range []string{"question", "command", "conversation", "assistant", "briefing", "unreadable"} {
		t.Run(kind, func(t *testing.T) { telegramProjectReply(t, kind) })
	}
}

func telegramProjectReply(t *testing.T, kind string) {
	homeDir := projectHome(t)
	b, home, api := newTelegramTest(t)
	project, other := projectStore(t)
	writeConsoleSourceRegistry(t, homeDir, []projectEntry{{Name: "A", Path: b.project}, {Name: "B", Path: project}})
	telegramBind(t, b, home)
	ctx, at := contractContext(t), time.Now()
	ref, homeRun := telegramAsked(t, home)
	_, otherRun := telegramAsked(t, other)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	designOK(t, err)
	defer listener.Close()
	b.wake = listener.Addr().String()
	record := func(key string, message int64) {
		designOK(t, other.SaveTelegramMessage(ctx, store.TelegramMessage{Key: key, ChatID: 42, MessageID: message, Task: ref, SentAt: at}))
	}
	send := func(message, id int64, text, card string) {
		b.accept(ctx, home, b.session, telegramUpdate{Message: &telegramMessage{ID: id, Chat: telegramChat{ID: 42}, Text: text, Reply: &telegramMessage{ID: message, Text: card}}})
	}
	wake := func() {
		conn := acceptTestConnection(t, listener)
		designOK(t, conn.Close())
	}
	switch kind {
	case "question":
		record(fmt.Sprintf("input:g/t:%d", otherRun), 101)
		send(101, 201, "A로 진행", "❓ T-5 | task")
		telegramCheckHumanAnswer(t, other, ref, otherRun)
		wake()
	case "command":
		request := newRunRequest(t, other, ref, []string{"echo", "B"}, "B 승인")
		record(fmt.Sprintf("request:g/t:%d", request.Seq), 102)
		send(102, 202, "승인", "🔧 T-5 | task\n[\"echo\",\"B\"]\n"+telegramRunInstructions)
		requests, err := other.RunRequests(ctx, ref)
		designOK(t, err)
		if len(requests) != 1 || requests[0].Approval == nil || !*requests[0].Approval {
			t.Fatal(requests, api.sends)
		}
		wake()
	case "conversation":
		telegramProjectConversation(t, other, record, send, wake)
	case "assistant":
		telegramProjectAlways(t, b, home, other, project, record, send, wake)
	case "briefing":
		telegramProjectBriefing(t, b, home, other, record, send, wake)
	case "unreadable":
		writeConsoleSourceRegistry(t, homeDir, []projectEntry{{Name: "A", Path: b.project}, {Name: "B", Path: filepath.Join(project, "missing")}})
		send(999, 209, "조회 실패", "")
		if len(api.sends) != 1 || api.sends[0]["text"] != "질문 조회 실패" {
			t.Fatal(api.sends)
		}
	}
	telegramProjectHomeUnchanged(t, home, homeRun)
	if kind != "briefing" {
		pending, err := home.PendingBriefing(ctx, at)
		if err != nil || pending != nil {
			t.Fatal("project reply became a home briefing", pending, err)
		}
	}
}

func telegramProjectConversation(t *testing.T, other *store.Store, record func(string, int64), send func(int64, int64, string, string), wake func()) {
	ctx, at := contractContext(t), time.Now()
	run := telegramEscalate(t, other)
	key := fmt.Sprintf("handover:g/t:%d", run)
	chat, err := other.AddHandoverChat(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, run, key, "분석", store.DesignAttachment{Name: "task.md", Mime: "text/plain", Data: []byte("B Task")}, "", "sandbox", nil, at)
	designOK(t, err)
	turn, err := other.HandoverTurn(ctx, key)
	designOK(t, err)
	designOK(t, other.AnswerDesignTurn(ctx, turn.ID, 0, "B 분석", store.DesignTurnMeta{}, at))
	record("handover-sent:"+strings.TrimPrefix(key, "handover:"), 103)
	_, _, err = other.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "먼저 처리할 글", Mode: "queue", RequestID: "console-first"}, at)
	designOK(t, err)
	send(103, 203, "B 대화로", "비서 분석")
	deliveries, err := other.DesignDeliveries(ctx, chat)
	designOK(t, err)
	if len(deliveries) != 3 || deliveries[2].Text != "B 대화로" || deliveries[2].Delivery != "queued" || deliveries[2].RequestID != "tg:42:203" {
		t.Fatal(deliveries)
	}
	wake()
}

func telegramProjectBriefing(t *testing.T, b *telegramBot, home, other *store.Store, record func(string, int64), send func(int64, int64, string, string), wake func()) {
	ctx, at := contractContext(t), time.Now()
	briefEngineState(t, b, true)
	record("blocked:g/t:1:reason", 105)
	// A foreign-chat record with the same message id must not capture this reply.
	designOK(t, other.SaveTelegramMessage(ctx, store.TelegramMessage{Key: "input:g/t:foreign", ChatID: 99, MessageID: 999, Task: graph.TaskRef{GoalID: "g", ID: "t"}, SentAt: at}))
	record("input:g/t:seed", 0)
	telegramProjectRecords(t, other)
	for i, message := range []int64{999, 105} {
		id := int64(205 + i)
		send(message, id, "홈 브리핑", "")
		found, err := home.HasBriefing(ctx, 42, id)
		if err != nil || !found {
			t.Fatal("reply did not reach home briefing", message, found, err)
		}
		found, err = other.HasBriefing(ctx, 42, id)
		if err != nil || found {
			t.Fatal("home briefing reached other project", message, found, err)
		}
		wake()
	}
}

func telegramProjectRecords(t *testing.T, other *store.Store) {
	ctx := contractContext(t)
	for _, tc := range []struct {
		chat, message int64
		want          bool
	}{{42, 0, false}, {42, 999, false}, {99, 999, true}, {42, 105, true}} {
		found, err := other.TelegramMessageKnown(ctx, tc.chat, tc.message)
		if err != nil || found != tc.want {
			t.Fatal(tc, found, err)
		}
	}
}

func telegramProjectAlways(t *testing.T, b *telegramBot, home, other *store.Store, project string, record func(string, int64), send func(int64, int64, string, string), wake func()) {
	ctx, at := contractContext(t), time.Now()
	writeTestFile(t, settingsPath(), `{"assistant":{"mode":"sandbox","rules":[],"detect_threshold":0.8}}`)
	beforeHome := readFileString(t, projectConfigPath(b.project))
	beforeOther := readFileString(t, projectConfigPath(project))
	_, _, run := assistantConsoleAsk(t, other, at)
	asks, err := other.PendingAssistantAsks(ctx)
	designOK(t, err)
	if len(asks) != 1 {
		t.Fatal(asks)
	}
	record(fmt.Sprintf("assistant-ask:%d:1", run), 104)
	send(104, 204, "항상", telegramAssistantCard(asks[0]))
	decision, err := other.AssistantDecision(ctx, run, 1)
	if err != nil || decision != "always" {
		t.Fatal(decision, err)
	}
	wake()
	cfg, err := config.Load(projectConfigPath(project))
	designOK(t, err)
	if cfg.Assistant == nil || len(cfg.Assistant.Rules) != 1 || cfg.Assistant.Rules[0].Target[0] != "echo" {
		t.Fatal("rule did not reach shared settings", cfg.Assistant)
	}
	if readFileString(t, projectConfigPath(b.project)) != beforeHome || readFileString(t, projectConfigPath(project)) != beforeOther {
		t.Fatal("always changed a project settings file")
	}
	asks, err = home.PendingAssistantAsks(ctx)
	if err != nil || len(asks) != 0 {
		t.Fatal("assistant decision reached home", asks, err)
	}
}

func telegramProjectHomeUnchanged(t *testing.T, home *store.Store, run int64) {
	ctx := contractContext(t)
	task, err := home.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || task.Status != graph.Blocked {
		t.Fatal("home task changed", task, err)
	}
	events, err := home.Events(ctx, run)
	if err != nil || len(events) != 0 {
		t.Fatal("answer reached home", events, err)
	}
	chats, err := home.DesignChats(ctx)
	if err != nil || len(chats) != 0 {
		t.Fatal("conversation reached home", chats, err)
	}
	requests, err := home.RunRequests(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || len(requests) != 0 {
		t.Fatal("approval reached home", requests, err)
	}
}
