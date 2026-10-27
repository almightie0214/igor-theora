package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestHandoverNotice(t *testing.T) {
	testHome(t)
	for _, state := range []string{"answer", "error", "notice", "long", "pending", "seed", "resolved", "deleted", "superseded"} {
		t.Run(state, func(t *testing.T) { handoverNoticeDelivery(t, state) })
	}
	for _, source := range []string{"analysis", "handover output", "telegram output"} {
		t.Run("reply/"+source, func(t *testing.T) { handoverNoticeReply(t, source) })
	}
	for _, state := range []string{"answered", "new Maestro running", "deleted", "told", "closed"} {
		t.Run("changed during send/"+state, func(t *testing.T) { handoverNoticeChanged(t, state) })
		t.Run("changed behind reply/"+state, func(t *testing.T) { handoverNoticeBehindReply(t, state, false) })
		if state != "new Maestro running" {
			t.Run("changed while reply/"+state, func(t *testing.T) { handoverNoticeBehindReply(t, state, true) })
		}
	}
	for _, row := range []struct {
		name string
		size int
	}{{"at limit", 0}, {"just over", 1}, {"oversized", 4000}} {
		t.Run("project label/"+row.name, func(t *testing.T) { handoverNoticeProjectLabel(t, row.size) })
	}
	t.Run("busy queue", handoverNoticeQueue)
	t.Run("inbox", handoverNoticeInbox)
	t.Run("question reply", handoverNoticeQuestion)
	for _, state := range []string{"first sent", "first continued", "done before finish", "later sent", "external tell", "paused", "paused sent", "paused external", "paused resolved", "closed sent"} {
		t.Run("outcome/"+state, func(t *testing.T) { handoverNoticeOutcome(t, state) })
	}
	for _, row := range []struct{ name, text string }{
		{"코리스", "코리스"},
		{"**코리스**", "**코리스**"},
		{"`<&>`", "`&lt;&amp;&gt;`"},
	} {
		t.Run("outcome/paused name "+row.name, func(t *testing.T) { handoverNoticePausedName(t, row.name, row.text) })
	}
	for _, kind := range []string{"question", "gate"} {
		for _, opened := range []bool{false, true} {
			t.Run(fmt.Sprintf("suppression/%s/%t", kind, opened), func(t *testing.T) { handoverNoticeSuppression(t, kind, opened) })
		}
	}
}

func handoverNoticeOutcome(t *testing.T, state string) {
	b, s, api := newTelegramTest(t)
	ctx, at := contractContext(t), time.Now().Truncate(time.Second)
	telegramBind(t, b, s)
	turn, key := handoverNoticeOutcomeState(t, b, s, state, at)
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	task, err := s.Task(ctx, ref)
	designOK(t, err)
	notices, err := telegramHandoverNotice(ctx, s, task, state == "closed sent", b.project)
	designOK(t, err)
	want := map[string]bool{"first sent": true, "first continued": true, "done before finish": true, "paused": true}[state]
	if len(notices) != boolCount(want) {
		t.Fatal(state, notices)
	}
	if !want {
		return
	}
	cfg, session, _ := b.sendSession()
	for i := 0; i < 2; i++ {
		_, err := b.sendNotice(ctx, s, notices[0], cfg, session)
		designOK(t, err)
	}
	if len(api.sends) != 1 {
		t.Fatal("duplicate report", api.sends)
	}
	if state != "paused" {
		if !strings.HasPrefix(notices[0].text, "🧭 T-5 | task 넘김 처리\n") || !strings.Contains(api.sends[0]["text"].(string), "<b>원인</b>") {
			t.Fatal(notices, api.sends)
		}
		return
	}
	if !strings.HasPrefix(notices[0].key, "handover-paused:") || !strings.Contains(notices[0].text, "Theora 대화가 멈췄습니다\n사람 선택") {
		t.Fatal(notices)
	}
	handoverNoticeSendReply(t, b, s, 1, 77, "다시 처리해")
	_, turns, err := s.DesignChat(ctx, turn.ChatID)
	designOK(t, err)
	if len(turns) != 2 || turns[1].Text != "다시 처리해" {
		t.Fatal("paused report reply missed original chat", turns)
	}
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "처리했습니다", store.DesignTurnMeta{}, at))
	designOK(t, s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: at}))
	notices, err = telegramHandoverNotice(ctx, s, task, false, b.project)
	designOK(t, err)
	if len(notices) != 1 || notices[0].key != "handover-sent:"+strings.TrimPrefix(key, "handover:") {
		t.Fatal(notices)
	}
	_, err = b.sendNotice(ctx, s, notices[0], cfg, session)
	designOK(t, err)
	if len(api.sends) != 2 {
		t.Fatal("finished turn after pause did not report", api.sends)
	}
}

func handoverNoticePausedName(t *testing.T, name, text string) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	designOK(t, config.SaveAssistantSettings(settingsPath(), name, "sandbox", nil, 0.8, nil))
	at := time.Now()
	handoverNoticeOutcomeState(t, b, s, "paused", at)
	source := consoleProjectSource{Path: b.project}
	more, err := b.notifyProject(t.Context(), s, source)
	designOK(t, err)
	if !more || len(api.sends) != 1 || api.sends[0]["parse_mode"] != "HTML" || !strings.Contains(api.sends[0]["text"].(string), text+" 대화가 멈췄습니다\n사람 선택") {
		t.Fatal(more, api.sends)
	}
}

func handoverNoticeOutcomeState(t *testing.T, b *telegramBot, s *store.Store, state string, at time.Time) (store.DesignTurn, string) {
	ctx := contractContext(t)
	turn, key := handoverNoticeStart(t, b, s)
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	paused := strings.HasPrefix(state, "paused")
	told := map[string]bool{"first sent": true, "first continued": true, "done before finish": true, "closed sent": true, "paused sent": true}[state]
	if state == "first continued" {
		for i := 0; i < 2; i++ {
			run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
			designOK(t, err)
			designOK(t, s.SetDesignTurnRun(ctx, turn.ID, run))
			turn.RunID = run
			designOK(t, s.FinishRun(ctx, run, "failed", graph.Interrupted, `{}`, store.Usage{}, at))
		}
	}
	if told {
		designOK(t, s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: at}))
	}
	if state == "done before finish" {
		_, err := compareDB(t, b.project).ExecContext(ctx, `UPDATE tasks SET status='done',blocked_reason='' WHERE goal_id='g' AND id='t'`)
		designOK(t, err)
	}
	if !paused {
		designOK(t, s.AnswerDesignTurn(ctx, turn.ID, turn.RunID, "**원인** 처리했습니다", store.DesignTurnMeta{}, at))
	}
	if state == "later sent" {
		_, next, err := s.AddDesignTurn(ctx, turn.ChatID, store.DesignTurnInput{Text: "수정 지시", RequestID: "later"}, at)
		designOK(t, err)
		designOK(t, s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", next), SentAt: at}))
	}
	if state == "later sent" || state == "external tell" || state == "paused external" {
		designOK(t, s.Tell(ctx, ref, "진행하세요", "human"))
	}
	if state == "paused resolved" {
		designOK(t, s.Answer(ctx, ref, "진행", "human"))
	}
	if state == "closed sent" {
		_, err := s.CloseGoal(ctx, "g", "닫음", "human")
		designOK(t, err)
	}
	if paused {
		designOK(t, s.PauseDesignQueue(ctx, turn.ChatID))
	}
	return turn, key
}

func handoverNoticeSuppression(t *testing.T, kind string, opened bool) {
	b, s, api := newTelegramTest(t)
	ctx := contractContext(t)
	telegramBind(t, b, s)
	var blocking int64
	if kind == "gate" {
		_, blocking = telegramGateBlocked(t, s)
	} else {
		_, blocking = telegramAsked(t, s)
	}
	telegramEscalate(t, s)
	if opened {
		designOK(t, b.openHandoverChats(ctx, s))
	}
	designOK(t, s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()))
	designOK(t, b.notify(ctx, s))
	var plain, limit int
	for _, send := range api.sends {
		text := send["text"].(string)
		if strings.Contains(text, lang.Text(lang.Current(), " 조율자 한도 도달")) {
			limit++
		} else {
			plain++
		}
	}
	want := 1
	if kind == "gate" {
		want = 2
	}
	if opened {
		want = 0
	}
	if plain != want || limit != 1 {
		t.Fatal(kind, opened, api.sends)
	}
}

func handoverNoticeProjectLabel(t *testing.T, extra int) {
	home := projectHome(t)
	b, startup, api := newTelegramTest(t)
	project, s := projectStore(t)
	ctx := contractContext(t)
	footer := "\n이 메시지에 답장하면 이 대화로 이어집니다"
	answer := "원인"
	width := 4000 - len([]rune("🧭 T-5 | task ·  넘김 처리\n"+answer+footer)) + extra
	if extra == 4000 {
		width = 4000
	}
	name := strings.Repeat("이", width)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "A", Path: b.project}, {Name: name, Path: project}})
	telegramBind(t, b, startup)
	telegramAsked(t, s)
	run := telegramEscalate(t, s)
	designOK(t, b.openHandoverChats(ctx, s, project))
	key := fmt.Sprintf("handover:g/t:%d", run)
	turn, err := s.HandoverTurn(ctx, key)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, answer, store.DesignTurnMeta{}, time.Now()))
	designOK(t, s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: time.Now()}))
	source := telegramNoticeSource(project)
	notices, err := telegramProjectCandidates(ctx, s, source, 42, time.Now())
	designOK(t, err)
	var analysis string
	for _, n := range notices {
		if n.key == "handover-sent:"+strings.TrimPrefix(key, "handover:") {
			analysis = n.text
		}
	}
	if len([]rune(analysis)) != 4000 || !strings.HasPrefix(analysis, "🧭 T-5 | task · 이") || !strings.HasSuffix(analysis, footer) {
		t.Fatal("project analysis lost its label, reply guidance or length bound", len([]rune(analysis)))
	}
	if extra == 0 {
		if analysis != "🧭 T-5 | task · "+name+" 넘김 처리\n"+answer+footer {
			t.Fatal("an analysis at the limit was clipped")
		}
	} else if !strings.HasSuffix(analysis, "… 전체는 콘솔 대화 화면"+footer) {
		t.Fatal("clipped label lost console guidance")
	}
	more, err := b.notifyProject(ctx, s, source)
	designOK(t, err)
	if !more || len(api.sends) != 1 || api.sends[0]["text"] != analysis {
		t.Fatal("bounded project candidate did not reach Telegram", more, api.sends)
	}
}

func handoverNoticeStart(t *testing.T, b *telegramBot, s *store.Store) (store.DesignTurn, string) {
	ctx := contractContext(t)
	telegramAsked(t, s)
	run := telegramEscalate(t, s)
	designOK(t, b.openHandoverChats(ctx, s))
	key := fmt.Sprintf("handover:g/t:%d", run)
	turn, err := s.HandoverTurn(ctx, key)
	designOK(t, err)
	return turn, key
}

func handoverNoticeState(t *testing.T, b *telegramBot, s *store.Store, state string) (string, string) {
	ctx := contractContext(t)
	if state != "seed" {
		telegramBind(t, b, s)
	}
	turn, key := handoverNoticeStart(t, b, s)
	answer := "원인입니다\n지시 답안입니다\n보낼까요?"
	if state == "long" {
		answer = strings.Repeat("분석", 3000)
	}
	switch state {
	case "error":
		answer = "분석하지 못했습니다"
		designOK(t, s.FailDesignTurn(ctx, turn.ID, 0, answer, store.DesignTurnMeta{}))
	case "notice":
		answer = "분석 안내"
		designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "", store.DesignTurnMeta{Notice: answer}, time.Now()))
	case "pending":
	default:
		designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, answer, store.DesignTurnMeta{}, time.Now()))
	}
	switch state {
	case "seed":
		telegramBind(t, b, s)
	case "resolved":
		designOK(t, s.Answer(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, "선택", "human"))
	case "deleted":
		designOK(t, s.DeleteDesignChat(ctx, turn.ChatID))
	case "superseded":
		seedRun(t, s, "maestro", 2)
	}
	return key, answer
}

func handoverNoticeDelivery(t *testing.T, state string) {
	b, s, api := newTelegramTest(t)
	ctx := contractContext(t)
	key, answer := handoverNoticeState(t, b, s, state)
	designOK(t, b.notify(ctx, s))
	designOK(t, b.notify(ctx, s))
	var analyses []string
	for _, sent := range api.sends {
		text := sent["text"].(string)
		if strings.HasPrefix(text, "❓ T-5 | task 넘김 처리 못 함\n") {
			analyses = append(analyses, text)
		}
	}
	want := state == "answer" || state == "error" || state == "long" || state == "notice"
	if len(analyses) != boolCount(want) {
		t.Fatal(state, api.sends)
	}
	recorded, err := s.HasTelegramMessage(ctx, "handover-sent:"+strings.TrimPrefix(key, "handover:"))
	designOK(t, err)
	if recorded != (want || state == "seed") {
		t.Fatal(state, "transmission record", recorded)
	}
	if want {
		handoverNoticeContents(t, api, analyses[0], state, answer)
	}
}

func handoverNoticeContents(t *testing.T, api *telegramFixture, text, state, answer string) {
	if len(api.sends) != 1 || api.sends[0]["parse_mode"] != "HTML" {
		t.Fatal("only the formatted result should be sent", api.sends)
	}
	if !strings.HasSuffix(text, "\n이 메시지에 답장하면 이 대화로 이어집니다") {
		t.Fatal(text)
	}
	if state == "long" {
		if len([]rune(text)) != 4000 || !strings.Contains(text, "… 전체는 콘솔 대화 화면") {
			t.Fatal("long analysis lost clipping or console guidance", len([]rune(text)))
		}
	} else {
		if state == "error" {
			answer += "\n사람 선택"
		}
		if text != "❓ T-5 | task 넘김 처리 못 함\n"+answer+"\n이 메시지에 답장하면 이 대화로 이어집니다" {
			t.Fatal(text)
		}
	}
}

func handoverNoticeReply(t *testing.T, source string) {
	b, s, api := newTelegramTest(t)
	ctx, at := contractContext(t), time.Now()
	telegramBind(t, b, s)
	var turn store.DesignTurn
	var message int64
	if source == "telegram output" {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 10, Chat: telegramChat{ID: 42}, Text: "일반 질문"}})
		turns, err := s.PendingDesignTurns(ctx)
		designOK(t, err)
		if len(turns) != 1 {
			t.Fatal(turns)
		}
		turn = turns[0]
	} else {
		turn, _ = handoverNoticeStart(t, b, s)
	}
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "첫 답", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	message = int64(len(api.sends))
	if source == "handover output" {
		handoverNoticeSendReply(t, b, s, message, 20, "고쳐 줘")
		_, turns, err := s.DesignChat(ctx, turn.ChatID)
		designOK(t, err)
		if len(turns) != 2 {
			t.Fatal(turns)
		}
		turn = turns[1]
		designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "고친 답", store.DesignTurnMeta{}, at))
		designOK(t, b.notify(ctx, s))
		message = int64(len(api.sends))
	}
	// A stopped queue must open for a new Telegram reply, but not for its duplicate.
	designOK(t, s.PauseDesignQueue(ctx, turn.ChatID))
	handoverNoticeSendReply(t, b, s, message, 30, "보내")
	handoverNoticeSendReply(t, b, s, message, 30, "보내")
	pending, err := s.PendingDesignTurns(ctx)
	designOK(t, err)
	if len(pending) != 1 || pending[0].ChatID != turn.ChatID || pending[0].Text != "보내" || pending[0].AcceptsChoices {
		t.Fatal("reply did not open its original conversation", pending, api.sends)
	}
	in := pending[0]
	deliveries, err := s.DesignDeliveries(ctx, in.ChatID)
	designOK(t, err)
	if deliveries[len(deliveries)-1].RequestID != "tg:42:30" {
		t.Fatal(deliveries)
	}
	before := len(api.sends)
	designOK(t, s.AnswerDesignTurn(ctx, in.ID, 0, "전달 결과", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	designOK(t, b.notify(ctx, s))
	if len(api.sends) != before+1 || api.sends[before]["text"] != "전달 결과" {
		t.Fatal("reply answer was not sent once", api.sends)
	}
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 {
		t.Fatal("reply created a different conversation", chats)
	}
	designOK(t, s.DeleteDesignChat(ctx, in.ChatID))
	handoverNoticeSendReply(t, b, s, message, 31, "다시")
	if api.sends[len(api.sends)-1]["text"] != "이 대화는 삭제되었습니다" {
		t.Fatal(api.sends)
	}
	chats, err = s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 0 {
		t.Fatal("deleted reply created input", chats)
	}
}

func handoverNoticeSendReply(t *testing.T, b *telegramBot, s *store.Store, message, id int64, text string) {
	b.accept(contractContext(t), s, b.session, telegramUpdate{Message: &telegramMessage{ID: id, Chat: telegramChat{ID: 42}, Text: text, Reply: &telegramMessage{ID: message}}})
}

func handoverNoticeChanged(t *testing.T, state string) {
	b, s, api := newTelegramTest(t)
	ctx := contractContext(t)
	telegramBind(t, b, s)
	turn, key := handoverNoticeStart(t, b, s)
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "원인", store.DesignTurnMeta{}, time.Now()))
	hold := api.holdSends()
	t.Cleanup(func() { api.releaseSends(hold) })
	accepted := make(chan struct{})
	cfg, session, _ := b.sendSession()
	go func() {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 100, Chat: telegramChat{ID: 42}, Text: "/status"}})
		close(accepted)
	}()
	telegramWait(t, ctx, hold.entered, "the status send")
	done := make(chan error, 1)
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	notices, err := telegramHandoverNotice(ctx, s, task, false, b.project)
	designOK(t, err)
	go func() { _, err := b.sendNotice(ctx, s, notices[0], cfg, session); done <- err }()
	handoverNoticeExpire(t, s, turn, state)
	api.releaseSends(hold)
	telegramWait(t, ctx, accepted, "status completion")
	designOK(t, telegramWait(t, ctx, done, "notification completion"))
	recorded, err := s.HasTelegramMessage(ctx, "handover-sent:"+strings.TrimPrefix(key, "handover:"))
	designOK(t, err)
	if recorded || len(api.sends) != 1 {
		t.Fatal("expired candidate sent an analysis", recorded, api.sends)
	}
}

// Pauses the post-lock session check, after an older response has released sendMu.
type handoverSendContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
	release <-chan struct{}
}

func (c *handoverSendContext) Err() error {
	c.once.Do(func() {
		close(c.entered)
		select {
		case <-c.release:
		case <-c.Context.Done():
		}
	})
	return c.Context.Err()
}

func handoverNoticeBehindReply(t *testing.T, state string, held bool) {
	b, s, api := newTelegramTest(t)
	ctx := contractContext(t)
	telegramBind(t, b, s)
	turn, key := handoverNoticeStart(t, b, s)
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "원인", store.DesignTurnMeta{}, time.Now()))
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	notices, err := telegramHandoverNotice(ctx, s, task, false, b.project)
	designOK(t, err)
	if len(notices) != 1 {
		t.Fatal(notices)
	}
	paused, release := context.WithCancel(ctx)
	defer release()
	session := &handoverSendContext{Context: b.session, entered: make(chan struct{}), release: paused.Done()}
	b.mu.Lock()
	b.session = session
	b.mu.Unlock()
	cfg, sampled, _ := b.sendSession()
	hold := api.holdSends()
	t.Cleanup(func() { api.releaseSends(hold) })
	accepted := make(chan struct{})
	go func() {
		b.accept(ctx, s, sampled, telegramUpdate{Message: &telegramMessage{ID: 100, Chat: telegramChat{ID: 42}, Text: "/status"}})
		close(accepted)
	}()
	telegramWait(t, ctx, hold.entered, "the status response holding sendMu")
	done := make(chan error, 1)
	go func() {
		_, err := b.sendNotice(ctx, s, notices[0], cfg, sampled)
		done <- err
	}()
	if held {
		handoverNoticeExpire(t, s, turn, state)
		release()
	}
	api.releaseSends(hold)
	telegramWait(t, ctx, accepted, "status response completion")
	if !held {
		telegramWait(t, ctx, session.entered, "the analysis post-lock session check")
		handoverNoticeExpire(t, s, turn, state)
		release()
	}
	designOK(t, telegramWait(t, ctx, done, "analysis send completion"))
	recorded, err := s.HasTelegramMessage(ctx, "handover-sent:"+strings.TrimPrefix(key, "handover:"))
	designOK(t, err)
	if recorded || len(api.sends) != 1 {
		t.Fatal("analysis expired behind a reply was sent", recorded, api.sends)
	}
}

func handoverNoticeExpire(t *testing.T, s *store.Store, turn store.DesignTurn, state string) {
	ctx := contractContext(t)
	if state == "told" {
		designOK(t, s.SaveTelegramMessage(ctx, store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: time.Now()}))
	} else if state == "deleted" {
		designOK(t, s.DeleteDesignChat(ctx, turn.ChatID))
	} else {
		handoverChatChange(t, s, graph.TaskRef{GoalID: "g", ID: "t"}, state)
	}
}

func handoverNoticeQueue(t *testing.T) {
	testHome(t)
	b, s, _ := newTelegramTest(t)
	ctx, at := contractContext(t), time.Now()
	telegramBind(t, b, s)
	turn, _ := handoverNoticeStart(t, b, s)
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "원인", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	_, _, err := s.AddDesignTurn(ctx, turn.ChatID, store.DesignTurnInput{Text: "먼저 처리할 글", Mode: "queue", RequestID: "console-first"}, at)
	designOK(t, err)
	handoverNoticeSendReply(t, b, s, 1, 50, "뒤에 처리")
	deliveries, err := s.DesignDeliveries(ctx, turn.ChatID)
	designOK(t, err)
	if len(deliveries) != 3 || deliveries[2].Text != "뒤에 처리" || deliveries[2].Delivery != "queued" {
		t.Fatal("reply did not queue behind active input", deliveries)
	}
	brief, err := s.HasBriefing(ctx, 42, 50)
	designOK(t, err)
	if brief {
		t.Fatal("conversation reply also became a briefing")
	}
	designOK(t, s.PauseDesignQueue(ctx, turn.ChatID))
	handoverNoticeSendReply(t, b, s, 1, 50, "뒤에 처리")
	pending, err := s.PendingDesignTurns(ctx)
	designOK(t, err)
	if len(pending) != 0 {
		t.Fatal("duplicate reply reopened paused queue", pending)
	}
}

func handoverNoticeInbox(t *testing.T) {
	testHome(t)
	b, s, _ := newTelegramTest(t)
	ctx := contractContext(t)
	turn, key := handoverNoticeStart(t, b, s)
	read := func() []consoleRow {
		tasks, err := s.Tasks(ctx, "g")
		designOK(t, err)
		d := &consoleData{Project: consoleRow{"path": b.project}}
		designOK(t, consoleActionInbox(ctx, s, d, tasks, map[string]bool{}))
		var rows []consoleRow
		for _, row := range d.Inbox {
			if row["kind"] == "handover" {
				rows = append(rows, row)
			}
		}
		return rows
	}
	if rows := read(); len(rows) != 0 {
		t.Fatal("unfinished analysis in inbox", rows)
	}
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "원인\n답안\n셋째 줄", store.DesignTurnMeta{}, time.Now()))
	rows := read()
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	for field, want := range (consoleRow{"chat": turn.ChatID, "key": key, "goal": "g", "task": "t", "title": "T-5 | task", "text": "원인\n답안", "assistant_name": "Theora"}) {
		if rows[0][field] != want {
			t.Fatal(field, rows[0][field], want)
		}
	}
	designOK(t, config.SaveAssistantSettings(settingsPath(), "코리스", "sandbox", nil, 0.8, nil))
	if rows := read(); len(rows) != 1 || rows[0]["assistant_name"] != "코리스" {
		t.Fatal("inbox display name did not follow settings", rows)
	}
	designOK(t, s.DeleteDesignChat(ctx, turn.ChatID))
	if rows := read(); len(rows) != 0 {
		t.Fatal("deleted conversation in inbox", rows)
	}
	telegramEscalate(t, s)
	designOK(t, b.openHandoverChats(ctx, s))
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	if len(chats) != 1 {
		t.Fatal(chats)
	}
	_, turns, err := s.DesignChat(ctx, chats[0].ID)
	designOK(t, err)
	designOK(t, s.FailDesignTurn(ctx, turns[0].ID, 0, "분석 오류", store.DesignTurnMeta{}))
	if rows := read(); len(rows) != 1 || rows[0]["text"] != "분석 오류" {
		t.Fatal(rows)
	}
	designOK(t, s.Answer(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, "진행", "human"))
	if rows := read(); len(rows) != 0 {
		t.Fatal("resolved handover in inbox", rows)
	}
}

func handoverNoticeQuestion(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	ctx := contractContext(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	run := telegramEscalate(t, s)
	designOK(t, b.notify(ctx, s))
	designOK(t, b.openHandoverChats(ctx, s))
	turn, err := s.HandoverTurn(ctx, fmt.Sprintf("handover:g/t:%d", run))
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, turn.ID, 0, "원인", store.DesignTurnMeta{}, time.Now()))
	designOK(t, b.notify(ctx, s))
	handoverNoticeSendReply(t, b, s, 1, 90, "A로 진행")
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	_, turns, err := s.DesignChat(ctx, turn.ChatID)
	designOK(t, err)
	if task.Status != graph.ReadyStatus || len(turns) != 1 || api.sends[len(api.sends)-1]["text"] != "답변을 기록했습니다" {
		t.Fatal(task, turns, api.sends)
	}
}
