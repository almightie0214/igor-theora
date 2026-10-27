package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func caseTelegramFreeTextCreatesBriefing(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx := context.Background()
	m := &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: "지금 어때?", Reply: &telegramMessage{ID: 999}}
	b.accept(ctx, s, b.session, telegramUpdate{ID: 1, Message: m})
	if len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), lang.Text(lang.Current(), "엔진이 꺼져 있어 보고자가 없습니다\n")) {
		t.Fatal(api.sends)
	}
	if pending, err := s.PendingBriefing(ctx, time.Now()); err != nil || pending != nil {
		t.Fatal(pending, err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 3, Chat: telegramChat{ID: 42}, Text: "/help"}})
	if help := api.sends[len(api.sends)-1]["text"].(string); !strings.Contains(help, lang.Text(lang.Current(), "보고자")) || strings.Contains(help, "담당자") {
		t.Fatal("help does not name the briefer", help)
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
	conn := acceptTestConnection(t, listener)
	conn.Close()
	pending, err := s.PendingBriefing(ctx, time.Now())
	if err != nil || pending == nil {
		t.Fatal(pending, err)
	}
	checkBriefDuplicate(t, b, s, api, m, ch, take)
	checkBriefAdmission(t, b, s, api)
}

func briefEngineState(t *testing.T, b *telegramBot, running bool) {
	pid := 0
	if running {
		pid = os.Getpid()
	}
	if err := writeParentState(parentState{PID: pid}); err != nil {
		t.Fatal(err)
	}
}

func checkBriefAdmission(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture) {
	ctx := context.Background()

	b.wake = testWakeAddress(t)
	for id := int64(2); id <= 4; id++ {
		m := &telegramMessage{ID: id, Chat: telegramChat{ID: 42}, Text: "question", Reply: &telegramMessage{ID: 999}}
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
	m := &telegramMessage{ID: 5, Chat: telegramChat{ID: 42}, Text: "after error", Reply: &telegramMessage{ID: 999}}
	b.accept(ctx, s, b.session, telegramUpdate{ID: 5, Message: m})
	if ok, err := s.HasBriefing(ctx, 42, 5); !ok || err != nil {
		t.Fatal(ok, err)
	}
	briefEngineState(t, b, false)
	before := len(api.sends)
	cfg, session, _ := b.sendSession()
	if _, err := b.sendBriefings(ctx, s, time.Now().Add(11*time.Minute), cfg, session); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != before+4 {
		t.Fatal(api.sends)
	}
	if api.sends[len(api.sends)-1]["text"] != lang.Text(lang.Current(), "보고자가 답하지 못했습니다(시간 초과)") {
		t.Fatal(api.sends)
	}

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

func checkBriefDuplicate(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, m *telegramMessage, ch <-chan struct{}, take func() byte) {
	select {
	case <-ch:
		take()
	default:
	}
	before := len(api.sends)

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
