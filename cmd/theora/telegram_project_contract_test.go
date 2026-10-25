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

func caseTelegramSeedsEveryProject(t *testing.T) {
	for _, name := range []string{"bind", "unreadable", "register-before-bind"} {
		t.Run(name, func(t *testing.T) { telegramSeedProjects(t, name) })
	}
}

func telegramSeedProjects(t *testing.T, name string) {
	homeDir := projectHome(t)
	b, home, api := newTelegramTest(t)
	project, other := projectStore(t)
	ctx := contractContext(t)
	if name == "unreadable" {
		writeConsoleSourceRegistry(t, homeDir, []projectEntry{{Name: "B", Path: filepath.Join(project, "missing")}})
		before := readFileString(t, b.path())
		b.pending = &telegramChat{ID: 42, Type: "private"}
		_, code, err := b.action(ctx, "/telegram/bind", []byte(`{"chat_id":42}`), home)
		if code != 500 || err == nil || b.cfg.ChatID != 0 || readFileString(t, b.path()) != before {
			t.Fatal("failed seed saved a connection", code, err, b.cfg)
		}
		return
	}
	if name == "register-before-bind" {
		telegramSeedRegistration(t, b, home, other, project, api)
		return
	}
	writeConsoleSourceRegistry(t, homeDir, []projectEntry{{Name: "A", Path: b.project}, {Name: "B", Path: project}})
	homeKeys := telegramSeedFixture(t, home)
	otherKeys := telegramSeedFixture(t, other)
	state := parentState{RestartSteady: "2026-01-02T00:01:00Z", StoppedAt: "2026-01-02T00:02:00Z", StopReason: "exit"}
	designOK(t, writeParentState(state))
	homeKeys = append(homeKeys, "restart-steady:"+state.RestartSteady, "engine-stopped:"+state.StoppedAt)
	telegramBind(t, b, home)
	telegramSeedIDs(t, b.project, homeKeys)
	telegramSeedIDs(t, project, otherKeys)
	var systems int
	designOK(t, compareDB(t, project).QueryRowContext(ctx, "SELECT count(*) FROM telegram_messages WHERE key LIKE 'restart-%' OR key LIKE 'engine-stopped:%'").Scan(&systems))
	compareEqual(t, systems, 0)
	if len(api.sends) != 0 {
		t.Fatal("bind sent historical notices", api.sends)
	}
	telegramSeedPending(t, home, b.project)
	telegramSeedPending(t, other, project)
	designOK(t, b.notify(ctx, home))
	if len(api.sends) != 3 {
		t.Fatal("only the question and two approvals should send", api.sends)
	}
}

func telegramSeedPending(t *testing.T, s *store.Store, project string) {
	ctx := contractContext(t)
	notices, err := telegramProjectCandidates(ctx, s, project, 42, time.Now())
	designOK(t, err)
	pending := 0
	for _, n := range notices {
		if strings.HasPrefix(n.key, "input:") || strings.HasPrefix(n.key, "request:") || strings.HasPrefix(n.key, "assistant-ask:") {
			pending++
			found, err := s.HasTelegramMessage(ctx, n.key)
			if err != nil || found {
				t.Fatal("pending request was seeded", n.key, found, err)
			}
		}
	}
	if pending != 3 {
		t.Fatal("missing pending request fixture", notices)
	}
}

func telegramSeedHistory(t *testing.T, s *store.Store) []string {
	seedStatusFixGoal(t, s, "done")
	ref, _ := telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	task, err := s.Task(contractContext(t), ref)
	designOK(t, err)
	return []string{"goal:fix-7-1", telegramTaskNotice(task, nil, "").key}
}

func telegramSeedRepo(t *testing.T) (string, *store.Store) {
	dir := t.TempDir()
	existingRepo(t, dir)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	t.Cleanup(func() { designOK(t, s.Close()) })
	return dir, s
}

func telegramSeedIDs(t *testing.T, project string, keys []string) {
	db := compareDB(t, project)
	for _, key := range keys {
		var message int64
		designOK(t, db.QueryRowContext(contractContext(t), "SELECT message_id FROM telegram_messages WHERE key=?", key).Scan(&message))
		if message != 0 {
			t.Fatal("history was sent", key, message)
		}
	}
}

func telegramSeedFixture(t *testing.T, s *store.Store) []string {
	ctx, at := contractContext(t), time.Now()
	keys := telegramSeedHistory(t, s)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"question","title":"question","spec":"question","tasks":[{"id":"ask","title":"ask","spec":"ask","touches":["ask.txt"]}]}`))
	designOK(t, err)
	designOK(t, s.AddGoal(ctx, goal, tasks, edges))
	ref := graph.TaskRef{GoalID: "question", ID: "ask"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, run, "failed", graph.NeedsInput, `{}`, store.Usage{}, at))
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "어느 쪽?", MaxAttempts: 1})
	maestro, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, maestro, "succeeded", "", `{"action":"escalate","to":"human","reason":"사람 선택"}`, store.Usage{}, at))
	newRunRequest(t, s, graph.TaskRef{GoalID: "g", ID: "t"}, []string{"echo", "seed"}, "승인")
	output, err := s.AcceptAssistantTelegram(ctx, 42, 100, "이미 답한 입력", "", "sandbox", nil, at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, output, 0, "지난 출력", store.DesignTurnMeta{}, at))
	keys = append(keys, fmt.Sprintf("assistant-out:%d", output))
	foreign, err := s.AcceptAssistantTelegram(ctx, 99, 100, "다른 chat의 입력", "", "sandbox", nil, at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, foreign, 0, "다른 chat의 지난 출력", store.DesignTurnMeta{}, at))
	keys = append(keys, fmt.Sprintf("assistant-out:%d", foreign))
	_, _, assistantRun := assistantConsoleAsk(t, s, at)
	events, err := s.AssistantBlockedEvents(ctx)
	designOK(t, err)
	if len(events) != 1 || events[0].RunID != assistantRun {
		t.Fatal(events)
	}
	return append(keys, fmt.Sprintf("assistant-blocked:%d:%d", assistantRun, events[0].Seq))
}

func telegramSeedRegistration(t *testing.T, b *telegramBot, home, other *store.Store, project string, api *telegramFixture) {
	ctx, at := contractContext(t), time.Now()
	output, err := other.AcceptAssistantTelegram(ctx, 42, 100, "연결 전 입력", "", "sandbox", nil, at)
	designOK(t, err)
	designOK(t, other.AnswerDesignTurn(ctx, output, 0, "지난 B 출력", store.DesignTurnMeta{}, at))
	stub := &projectStub{}
	var out strings.Builder
	code, err := projectAddWithGit(ctx, arguments{project: project, name: "B"}, project, &out, projectStubInspect(t, project, stub), stubBoundary(stub))
	passedAdd(t, code, err, out.String())
	if b.cfg.ChatID != 0 {
		t.Fatal("registration required a connection")
	}
	key := fmt.Sprintf("assistant-out:%d", output)
	telegramSeedIDs(t, project, []string{key})
	telegramBind(t, b, home)
	notices, err := telegramProjectCandidates(ctx, other, project, 42, at)
	designOK(t, err)
	cfg, session, _ := b.sendSession()
	for _, n := range notices {
		_, err := b.sendNotice(ctx, other, n, cfg, session)
		designOK(t, err)
	}
	if len(api.sends) != 0 {
		t.Fatal("registered output reached the new connection", api.sends)
	}
}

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
