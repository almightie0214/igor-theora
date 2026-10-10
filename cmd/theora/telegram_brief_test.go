package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func briefEngineState(t *testing.T, b *telegramBot, running bool) {
	pid := 0
	if running {
		pid = os.Getpid()
	}
	writeTestFile(t, filepath.Join(b.project, ".theora", "data", "run.state"), fmt.Sprintf(`{"parent":{"pid":%d}}`, pid))
}

func TestTelegramFreeTextCreatesBriefing(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := context.Background()
	m := &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: "지금 어때?"}
	b.accept(ctx, s, b.session, telegramUpdate{ID: 1, Message: m})
	if len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "엔진이 꺼져 있어 담당자가 없습니다") {
		t.Fatal(api.sends)
	}
	if pending, err := s.PendingBriefing(ctx, time.Now()); err != nil || pending != nil {
		t.Fatal(pending, err)
	}
	briefEngineState(t, b, true)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	b.wake = listener.Addr().String()
	ch, take, remove := b.signals.subscribe()
	defer remove()
	select {
	case <-ch:
		take()
	default:
	}
	b.accept(ctx, s, b.session, telegramUpdate{ID: 1, Message: m})
	_ = listener.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("no wake", err)
	}
	conn.Close()
	pending, err := s.PendingBriefing(ctx, time.Now())
	if err != nil || pending == nil {
		t.Fatal(pending, err)
	}
	checkBriefDuplicate(t, b, s, api, m, ch, take)
	checkBriefAdmission(t, b, s, api)
}

func checkBriefDuplicate(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, m *telegramMessage, ch <-chan struct{}, take func() byte) {
	select {
	case <-ch:
		take()
	default:
	}
	before := len(api.sends)
	// A stopped engine must still ignore a previously stored message.
	briefEngineState(t, b, false)
	b.accept(context.Background(), s, b.session, telegramUpdate{ID: 1, Message: m})
	if len(api.sends) != before {
		t.Fatal("duplicate answered", api.sends)
	}
	select {
	case <-ch:
		t.Fatal("duplicate signalled")
	default:
	}
	briefEngineState(t, b, true)
}

func checkBriefAdmission(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture) {
	ctx := context.Background()
	// No wake listener: the row must survive a failed wake and time out later.
	b.wake = testWakeAddress(t)
	for id := int64(2); id <= 4; id++ {
		m := &telegramMessage{ID: id, Chat: telegramChat{ID: 42}, Text: "question", Reply: &struct {
			ID int64 `json:"message_id"`
		}{999}}
		b.accept(ctx, s, b.session, telegramUpdate{ID: id, Message: m})
	}
	if got := api.sends[len(api.sends)-1]["text"]; got != "앞의 질문을 처리 중입니다" {
		t.Fatal(api.sends)
	}
	bPending, err := s.PendingBriefing(ctx, time.Now())
	if err != nil || bPending == nil {
		t.Fatal(bPending, err)
	}
	if err := s.FailBriefing(ctx, bPending.ID, "budget_exhausted"); err != nil {
		t.Fatal(err)
	}
	m := &telegramMessage{ID: 5, Chat: telegramChat{ID: 42}, Text: "after error"}
	b.accept(ctx, s, b.session, telegramUpdate{ID: 5, Message: m})
	if ok, err := s.HasBriefing(ctx, 42, 5); !ok || err != nil {
		t.Fatal(ok, err)
	}
	briefEngineState(t, b, false)
	before := len(api.sends)
	if err := b.sendBriefings(ctx, s, time.Now().Add(11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != before+4 {
		t.Fatal(api.sends)
	}
	if api.sends[len(api.sends)-1]["text"] != "담당자가 답하지 못했습니다(시간 초과)" {
		t.Fatal(api.sends)
	}
	// Expired rows, even unsent, do not occupy the admission cap.
	if ok, err := s.AddBriefing(ctx, 42, 6, "old", time.Now().Add(-11*time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	briefEngineState(t, b, true)
	m.ID = 7
	b.accept(ctx, s, b.session, telegramUpdate{ID: 7, Message: m})
	if ok, err := s.HasBriefing(ctx, 42, 7); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestTelegramSendsBriefingAnswer(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := s.AddBriefing(ctx, 42, 77, "question", now); err != nil {
		t.Fatal(err)
	}
	row, err := s.PendingBriefing(ctx, now)
	if err != nil || row == nil {
		t.Fatal(row, err)
	}
	if err := s.AnswerBriefing(ctx, row.ID, 123, strings.Repeat("답", 4100), now); err != nil {
		t.Fatal(err)
	}
	api.status = 502
	if err := b.notify(ctx, s); err == nil {
		t.Fatal("send failure ignored")
	}
	rows, err := s.UnsentBriefings(ctx, 42, now)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	api.status = 0
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := b.sendBriefings(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 1 || api.sends[0]["reply_to_message_id"] != float64(77) || len([]rune(api.sends[0]["text"].(string))) != 4000 {
		t.Fatal(api.sends)
	}
	checkBriefTimeout(t, b, s, api, now)
}

func checkBriefTimeout(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, now time.Time) {
	ctx := context.Background()
	if _, err := s.AddBriefing(ctx, 42, 78, "timeout", now); err != nil {
		t.Fatal(err)
	}
	row, err := s.PendingBriefing(ctx, now)
	if err != nil || row == nil {
		t.Fatal(row, err)
	}
	if err := b.sendBriefings(ctx, s, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 2 || api.sends[1]["text"] != "담당자가 답하지 못했습니다(시간 초과)" || api.sends[1]["reply_to_message_id"] != float64(78) {
		t.Fatal(api.sends)
	}
	if err := s.AnswerBriefing(ctx, row.ID, 124, "late", now.Add(11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := b.sendBriefings(ctx, s, now.Add(12*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 2 {
		t.Fatal("late answer sent")
	}
}

func TestBriefGoalHiddenFromConsole(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	taskBefore, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := s.StartRun(ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := statusOutput(ctx, s, nil, &out, dir); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), store.BriefGoal) || strings.Contains(out.String(), "brief") {
		t.Fatal(out.String())
	}
	snapshot, err := consoleSnapshot(ctx, s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Goals) != 1 || len(snapshot.Tasks) != 1 {
		t.Fatal(snapshot)
	}
	done, err := consoleDone(ctx, s, url.Values{})
	if err != nil || strings.Contains(fmt.Sprint(done), store.BriefGoal) {
		t.Fatal(done, err)
	}
	taskAfter, _ := s.Task(ctx, ref)
	if taskBefore.Status != taskAfter.Status || taskAfter.Status != graph.ReadyStatus {
		t.Fatal(taskAfter)
	}
	checkBriefUsage(t, s, id)
}

func checkBriefUsage(t *testing.T, s *store.Store, id int64) {
	ctx := context.Background()
	if err := s.FinishRun(ctx, id, "succeeded", "", `{}`, store.Usage{Input: 10}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := usageOutput(ctx, s, nil, &out, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), store.BriefGoal) {
		t.Fatal("brief usage missing")
	}
}
