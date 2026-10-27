package main

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type telegramWatchEvent struct{ project, event string }

type telegramWatchCase struct {
	t                  *testing.T
	ctx                context.Context
	homeDir            string
	bot                *telegramBot
	home, other, third *store.Store
	b, c               string
	hub                *changeHub
	api                *telegramFixture
	ticks              chan time.Time
	rounds             chan []telegramWatchEvent
}

func newTelegramWatchCase(t *testing.T, bind bool) *telegramWatchCase {
	homeDir := projectHome(t)
	bot, home, api := newTelegramTest(t)
	b, other := projectStore(t)
	c, third := projectStore(t)
	writeConsoleSourceRegistry(t, homeDir, []projectEntry{{Name: "A", Path: bot.project, Prefix: "AA"}, {Name: "B", Path: b, Prefix: "BB"}, {Name: "C", Path: c, Prefix: "CC"}})
	if bind {
		telegramBind(t, bot, home)
	}
	w := &telegramWatchCase{t: t, ctx: contractContext(t), homeDir: homeDir, bot: bot, home: home, other: other, third: third, b: b, c: c, api: api, ticks: make(chan time.Time), rounds: make(chan []telegramWatchEvent, 10)}
	w.hub = &changeHub{project: bot.project, signals: bot.signals, sources: consoleProjectSources(bot.project)}
	bot.signals.hub = w.hub
	return w
}

func (w *telegramWatchCase) start(observe ...func(string, string)) {
	ctx, cancel := context.WithCancel(w.ctx)
	w.bot.noticeTicks = w.ticks
	var events []telegramWatchEvent
	w.bot.noticeObserved = func(project, event string) {
		for _, call := range observe {
			call(project, event)
		}
		if event != "idle" {
			events = append(events, telegramWatchEvent{project, event})
			return
		}
		select {
		case w.rounds <- events:
			events = nil
		case <-ctx.Done():
		}
	}
	control := newConsoleControl(ctx, w.bot.project, w.bot.wake, w.bot.signals)
	control.telegram = w.bot
	control.push = newPushStore(w.t.TempDir())
	done := make(chan error, 1)
	go func() { done <- control.watchNotices(ctx, control.push) }()
	w.t.Cleanup(func() {
		cancel()
		wait := context.WithoutCancel(w.ctx)
		if deadline, ok := w.ctx.Deadline(); ok {
			var stop context.CancelFunc
			wait, stop = context.WithDeadline(wait, deadline)
			defer stop()
		}
		designOK(w.t, telegramWait(w.t, wait, done, "notice watcher shutdown"))
	})
}

func (w *telegramWatchCase) next() []telegramWatchEvent {
	return telegramWait(w.t, w.ctx, w.rounds, "notice watcher round")
}

func (w *telegramWatchCase) tick() []telegramWatchEvent {
	select {
	case w.ticks <- time.Now():
	case <-w.ctx.Done():
		w.t.Fatal(w.ctx.Err())
	}
	return w.next()
}

func (w *telegramWatchCase) expect(events []telegramWatchEvent, event string, paths ...string) {
	var got []string
	for _, e := range events {
		if e.event == event {
			got = append(got, noticeProjectKey(e.project))
		}
	}
	want := make([]string, len(paths))
	for i, path := range paths {
		want[i] = noticeProjectKey(path)
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		w.t.Fatalf("%s paths: got %v want %v (events %v)", event, got, want, events)
	}
}

func (w *telegramWatchCase) sent() []consoleRow {
	w.api.mu.Lock()
	defer w.api.mu.Unlock()
	return append([]consoleRow(nil), w.api.sends...)
}

func (w *telegramWatchCase) commit(project string) {
	w.hub.commit(filepath.Join(project, ".theora", "data", "core.sqlite3"), []string{"runs"})
}

func caseTelegramNoticesByProject(t *testing.T) {
	t.Run("commit-tick-snapshot", telegramNoticeCommits)
	t.Run("session", telegramNoticeSession)
	t.Run("send-failure", telegramNoticeFailure)
	t.Run("registry", telegramNoticeRegistry)
	t.Run("home-only", telegramNoticeHomeOnly)
	for _, state := range []string{"missing", "broken"} {
		t.Run(state, func(t *testing.T) { telegramNoticeFallback(t, state) })
	}
}

func telegramNoticeCommits(t *testing.T) {
	w := newTelegramWatchCase(t, true)
	w.start()
	w.expect(w.next(), "check", w.bot.project, w.b, w.c)
	telegramAsked(t, w.other)
	run := telegramEscalate(t, w.other)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	designOK(t, err)
	defer listener.Close()
	w.bot.wake = listener.Addr().String()
	telegramWatchAnswer(w, w.other, w.b, run)
	w.commit(w.b)
	events := w.next()
	w.expect(events, "version", w.b)
	w.expect(events, "check", w.b)
	conn := acceptTestConnection(t, listener)
	designOK(t, conn.Close())
	key := fmt.Sprintf("handover-sent:g/t:%d", run)
	for _, s := range []*store.Store{w.home, w.other, w.third} {
		found, err := s.HasTelegramMessage(w.ctx, key)
		designOK(t, err)
		if found != (s == w.other) {
			t.Fatal("notice recorded in wrong project", found)
		}
	}
	sends := w.sent()
	if len(sends) != 1 || sends[0]["text"] != "🧭 T-5 | task · B 넘김 처리\n처리했습니다\n이 메시지에 답장하면 이 대화로 이어집니다" {
		t.Fatal(sends)
	}
	for _, s := range []*store.Store{w.home, w.other} {
		chats, err := s.DesignChats(w.ctx)
		designOK(t, err)
		if (s == w.other && len(chats) != 1) || (s == w.home && len(chats) != 0) {
			t.Fatal(chats)
		}
	}
	w.commit(w.b)
	events = w.next()
	w.expect(events, "version", w.b)
	w.expect(events, "check")
	w.hub.incoming(w.b, []string{"run.state"})
	events = w.next()
	w.expect(events, "version", w.b)
	w.expect(events, "check")
	root, err := engineRoot()
	designOK(t, err)
	w.commit(root)
	w.bot.signals.engineChanged(w.bot.project)
	events = w.next()
	w.expect(events, "check")
	w.expect(events, "version")
	w.expect(w.tick(), "check")
	telegramNoticeAskAgain(t, w)
	w.expect(w.tick(), "check", w.b)
	sends = w.sent()
	if len(sends) != 2 {
		t.Fatal(sends)
	}
	telegramNoticeSnapshot(w)
}

func telegramNoticeSnapshot(w *telegramWatchCase) {
	t := w.t
	// Registry edits without a list signal must not change labels in the commit path.
	writeConsoleSourceRegistry(t, w.homeDir, []projectEntry{{Name: "renamed-A", Path: w.bot.project, Prefix: "XA"}, {Name: "renamed-B", Path: w.b, Prefix: "XB"}})
	telegramNoticeAskAgain(t, w)
	seedStatusFixGoal(t, w.other, "done")
	w.commit(w.b)
	w.expect(w.next(), "check", w.b)
	sends := w.sent()
	if len(sends) != 4 {
		t.Fatal(sends)
	}
	var goal, question bool
	for _, send := range sends[2:] {
		text := send["text"].(string)
		goal = goal || strings.HasPrefix(text, "✅ BB-")
		question = question || strings.HasPrefix(text, "🧭 T-5 | task · B 넘김 처리\n")
		if strings.Contains(text, "renamed") {
			t.Fatal("candidate reread registry", text)
		}
	}
	if !goal || !question {
		t.Fatal(sends)
	}
}

func telegramNoticeAskAgain(t *testing.T, w *telegramWatchCase) {
	s := w.other
	ctx := contractContext(t)
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	designOK(t, s.Answer(ctx, ref, "A로 진행", "human"))
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	designOK(t, s.FinishRun(ctx, id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()))
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "새 질문", MaxAttempts: 1})
	run := telegramEscalate(t, s)
	telegramWatchAnswer(w, s, w.b, run)
}

func telegramWatchAnswer(w *telegramWatchCase, s *store.Store, project string, run int64) {
	t := w.t
	designOK(t, w.bot.openHandoverChats(w.ctx, s, project))
	turn, err := s.HandoverTurn(w.ctx, fmt.Sprintf("handover:g/t:%d", run))
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(w.ctx, turn.ID, 0, "처리했습니다", store.DesignTurnMeta{}, time.Now()))
	designOK(t, s.SaveTelegramMessage(w.ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: time.Now()}))
}

func telegramNoticeSession(t *testing.T) {
	w := newTelegramWatchCase(t, false)
	telegramAsked(t, w.other)
	run := telegramEscalate(t, w.other)
	armed, reached, release := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	w.start(func(project, event string) {
		if project != w.b || event != "check" {
			return
		}
		select {
		case <-armed:
			close(reached)
			select {
			case <-release:
			case <-w.ctx.Done():
			}
		default:
		}
	})
	w.expect(w.next(), "check", w.bot.project, w.b, w.c)
	if len(w.sent()) != 0 {
		t.Fatal(w.sent())
	}
	telegramWatchAnswer(w, w.other, w.b, run)
	before, err := w.other.DataVersion(w.ctx)
	designOK(t, err)
	armed <- struct{}{}
	// Isolate the session change from bind's write Open and historical notice seeding.
	w.bot.mu.Lock()
	w.bot.cfg.ChatID = 42
	w.bot.reset()
	w.bot.mu.Unlock()
	telegramWait(t, w.ctx, reached, "bound project check")
	after, err := w.other.DataVersion(w.ctx)
	designOK(t, err)
	if before != after {
		t.Fatal("bind fixture changed project DB", before, after)
	}
	once.Do(func() { close(release) })
	w.expect(w.next(), "check", w.bot.project, w.b, w.c)
	if len(w.sent()) != 1 {
		t.Fatal(w.sent())
	}
	w.expect(w.tick(), "check")
}

func telegramNoticeFailure(t *testing.T) {
	w := newTelegramWatchCase(t, true)
	w.start()
	w.next()
	telegramAsked(t, w.other)
	run := telegramEscalate(t, w.other)
	telegramWatchAnswer(w, w.other, w.b, run)
	w.api.mu.Lock()
	w.api.status = 500
	w.api.mu.Unlock()
	w.commit(w.b)
	w.expect(w.next(), "check", w.b)
	key := fmt.Sprintf("handover-sent:g/t:%d", run)
	found, err := w.other.HasTelegramMessage(w.ctx, key)
	designOK(t, err)
	if found {
		t.Fatal("failed send recorded")
	}
	w.api.mu.Lock()
	w.api.status = 0
	w.api.mu.Unlock()
	w.commit(w.b)
	w.expect(w.next(), "check", w.b)
	if len(w.sent()) != 1 {
		t.Fatal(w.sent())
	}
	w.commit(w.b)
	w.expect(w.next(), "check")
}

func telegramNoticeRegistry(t *testing.T) {
	w := newTelegramWatchCase(t, true)
	w.start()
	w.next()
	entries := []projectEntry{{Name: "A", Path: w.bot.project}, {Name: "B", Path: w.b}}
	writeConsoleSourceRegistry(t, w.homeDir, entries)
	w.bot.signals.change(w.c, []string{"projects"})
	w.expect(w.next(), "close", w.c)
	telegramAsked(t, w.third)
	telegramEscalate(t, w.third)
	w.commit(w.c)
	w.expect(w.tick(), "check")
	if len(w.sent()) != 0 {
		t.Fatal("removed project was checked", w.sent())
	}
	// Re-add C, then replace it with D without a projects notification.
	writeConsoleSourceRegistry(t, w.homeDir, append(entries, projectEntry{Name: "C", Path: w.c}))
	w.bot.signals.change(w.c, []string{"projects"})
	w.next()
	d, other := projectStore(t)
	writeConsoleSourceRegistry(t, w.homeDir, append(entries, projectEntry{Name: "D", Path: d}))
	telegramAsked(t, other)
	telegramEscalate(t, other)
	events := w.tick()
	w.expect(events, "close", w.c)
	w.expect(events, "check", d)
	w.expect(events, "version", w.bot.project, w.b, d)
	w.commit(w.c)
	w.expect(w.tick(), "check")
}

func telegramNoticeHomeOnly(t *testing.T) {
	w := newTelegramWatchCase(t, true)
	w.start()
	w.next()
	state := parentState{RestartSteady: "2026-01-02T00:01:00Z", StoppedAt: "2026-01-02T00:02:00Z", StopReason: "exit"}
	designOK(t, writeParentState(state))
	w.bot.signals.engineChanged(w.bot.project)
	w.expect(w.next(), "check")
	w.expect(w.tick(), "check")
	for _, key := range []string{"restart-steady:" + state.RestartSteady, "engine-stopped:" + state.StoppedAt} {
		for _, s := range []*store.Store{w.home, w.other, w.third} {
			found, err := s.HasTelegramMessage(w.ctx, key)
			designOK(t, err)
			if found != (s == w.home) {
				t.Fatal("system event recorded outside home", key, found)
			}
		}
	}
	if len(w.sent()) != 2 {
		t.Fatal(w.sent())
	}
}

func telegramNoticeFallback(t *testing.T, state string) {
	projectHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	path, err := projectRegistryFile()
	designOK(t, err)
	if state == "broken" {
		writeTestFile(t, path, `{broken`)
	}
	telegramAsked(t, s)
	telegramEscalate(t, s)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	idle := make(chan struct{}, 1)
	b.noticeTicks = make(chan time.Time)
	b.noticeObserved = func(_ string, event string) {
		if event == "idle" {
			select {
			case idle <- struct{}{}:
			case <-ctx.Done():
			}
		}
	}
	control := newConsoleControl(ctx, b.project, b.wake, b.signals)
	control.telegram = b
	control.push = newPushStore(t.TempDir())
	done := make(chan error, 1)
	go func() { done <- control.watchNotices(ctx, control.push) }()
	telegramWait(t, ctx, idle, "fallback check")
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 || len(api.sends) != 0 {
		t.Fatal(chats, api.sends)
	}
	seedStatusFixGoal(t, s, "done")
	b.signals.committed(b.project, []string{"tasks"})
	telegramWait(t, ctx, idle, "fallback goal check")
	if len(api.sends) != 1 || !strings.HasPrefix(api.sends[0]["text"].(string), "✅ G-") {
		t.Fatal(api.sends)
	}
	cancel()
	designOK(t, telegramWait(t, contractContext(t), done, "fallback shutdown"))
}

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
	notices, err := telegramProjectCandidates(ctx, s, telegramNoticeSource(project), 42, time.Now())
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
	notices, err := telegramProjectCandidates(ctx, other, telegramNoticeSource(project), 42, at)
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
	send(104, 204, "항상", telegramAssistantCard(asks[0], "Theora"))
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
