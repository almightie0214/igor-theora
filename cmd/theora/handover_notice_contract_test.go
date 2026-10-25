package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
	for _, state := range []string{"answered", "new Maestro running", "deleted"} {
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
}

func handoverNoticeProjectLabel(t *testing.T, extra int) {
	home := projectHome(t)
	b, startup, api := newTelegramTest(t)
	project, s := projectStore(t)
	ctx := contractContext(t)
	footer := "\n이 메시지에 답장하면 이 대화로 이어집니다"
	answer := "원인"
	width := 4000 - len([]rune("🧭 T-5 | task ·  비서 분석\n"+answer+footer)) + extra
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
		if analysis != "🧭 T-5 | task · "+name+" 비서 분석\n"+answer+footer {
			t.Fatal("an analysis at the limit was clipped")
		}
	} else if !strings.HasSuffix(analysis, "… 전체는 콘솔 대화 화면"+footer) {
		t.Fatal("clipped label lost console guidance")
	}
	more, err := b.notifyProject(ctx, s, source)
	designOK(t, err)
	if !more || len(api.sends) != 2 || api.sends[1]["text"] != analysis {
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
		if strings.HasPrefix(text, "🧭 T-5 | task 비서 분석\n") {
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
	if len(api.sends) != 2 || !strings.HasPrefix(api.sends[0]["text"].(string), "❓ T-5 | task\n") {
		t.Fatal("original question must precede analysis", api.sends)
	}
	if !strings.HasSuffix(text, "\n이 메시지에 답장하면 이 대화로 이어집니다") {
		t.Fatal(text)
	}
	if state == "long" {
		if len([]rune(text)) != 4000 || !strings.Contains(text, "… 전체는 콘솔 대화 화면") {
			t.Fatal("long analysis lost clipping or console guidance", len([]rune(text)))
		}
	} else if text != "🧭 T-5 | task 비서 분석\n"+answer+"\n이 메시지에 답장하면 이 대화로 이어집니다" {
		t.Fatal(text)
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
	done := make(chan error, 1)
	go func() { done <- b.notify(ctx, s) }()
	telegramWait(t, ctx, hold.entered, "the original question send")
	handoverNoticeExpire(t, s, turn, state)
	api.releaseSends(hold)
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
	notices, err := telegramHandoverNotice(ctx, s, task, false)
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
	if state == "deleted" {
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
	handoverNoticeSendReply(t, b, s, 2, 50, "뒤에 처리")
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
	handoverNoticeSendReply(t, b, s, 2, 50, "뒤에 처리")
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
		d := &consoleData{}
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
	if len(rows) != 1 || rows[0]["chat"] != turn.ChatID || rows[0]["key"] != key || rows[0]["goal"] != "g" || rows[0]["task"] != "t" || rows[0]["title"] != "T-5 | task" || rows[0]["text"] != "원인\n답안" {
		t.Fatal(rows)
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
	turn, _ := handoverNoticeStart(t, b, s)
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
