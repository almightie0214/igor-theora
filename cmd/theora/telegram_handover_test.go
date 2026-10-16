package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramRunningTellEscalation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		to    string
		count int
	}{{"human", 1}, {"", 1}, {"designer", 0}} {
		t.Run("to="+tc.to, func(t *testing.T) {
			t.Parallel()
			to := tc.to
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ctx := context.Background()
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			seedRun(t, s, "implement", 1)
			if err := s.Tell(ctx, ref, "DESIGN 충돌을 확인해 주세요", "human"); err != nil {
				t.Fatal(err)
			}
			id := seedRun(t, s, "maestro", 1)
			messages, err := s.OperatorMessages(ctx, ref)
			if err != nil || len(messages) != 1 {
				t.Fatal(messages, err)
			}
			if err := s.RecordMaestroTrigger(ctx, id, "message", messages[0].Seq, time.Now()); err != nil {
				t.Fatal(err)
			}
			result := `{"action":"escalate","reason":"사람이 DESIGN 충돌을 결정해야 합니다"`
			if to != "" {
				result += `,"to":"` + to + `"`
			}
			if err := s.FinishRun(ctx, id, "succeeded", "", result+`}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := b.notify(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			want := to != "designer"
			if len(api.sends) != tc.count || telegramSent(api, "🧭 g/t\n사람이 DESIGN 충돌을 결정해야 합니다") != want {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", id)); err != nil || yes != want {
				t.Fatal(yes, err)
			}
			task, err := s.Task(ctx, ref)
			if err != nil || task.Status != graph.Running {
				t.Fatal(task, err)
			}
		})
	}
}

func TestTelegramWaitsForMaestroHandover(t *testing.T) {
	t.Parallel()
	t.Run("needs_input without maestro", telegramWaitsNeedsInput)
	t.Run("needs_input answer", telegramWaitsAnswer)
	t.Run("needs_input escalate", telegramWaitsEscalate)
	t.Run("needs_input escalate answered outside Telegram", telegramWaitsOutsideAnswer)
	t.Run("needs_input limit after older escalate", telegramWaitsOlderEscalate)
	t.Run("blocked without maestro", telegramWaitsBlocked)
	t.Run("blocked retry", telegramWaitsRetry)
	t.Run("blocked escalate", telegramWaitsBlockedEscalate)
	t.Run("new blocking run waits again", telegramWaitsNewBlock)
}

func telegramWaitsNeedsInput(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "❓") || telegramSent(api, "⛔") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsAnswer(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramAsked(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "maestro", 1)
	if err := s.Answer(ctx, ref, "설계대로 진행\n결정 상세", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"설계대로 진행\n결정 상세"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	if telegramSent(api, "❓") || telegramSent(api, "⛔") || len(api.sends) != 1 || !strings.Contains(api.sends[0]["text"].(string), "🧭 Maestro 결정") {
		t.Fatal(api.sends)
	}
	yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("decision:g/t:%d", id))
	if err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsEscalate(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, id := telegramAsked(t, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 0 {
		t.Fatal(err, api.sends)
	}
	maestro := telegramEscalate(t, s)
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	question := telegramQuestionID(api)
	if question == 0 || len(api.sends) != 1 || telegramSent(api, "🧭") || !strings.Contains(api.sends[question-1]["text"].(string), "사람 선택") || api.sends[question-1]["reply_markup"] == nil {
		t.Fatal(api.sends)
	}
	m := &telegramMessage{Chat: telegramChat{ID: 42}, Text: "A로 진행", Reply: &telegramMessage{ID: question}}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	telegramCheckHumanAnswer(t, s, ref, id)
	for range 2 {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if telegramSent(api, "🧭 g/t") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramCheckHumanAnswer(t *testing.T, s *store.Store, ref graph.TaskRef, id int64) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatal(task, err)
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, "A로 진행") {
		t.Fatal(events, err)
	}
}

func telegramWaitsOutsideAnswer(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramAsked(t, s)
	maestro := telegramEscalate(t, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 1 {
		t.Fatal(err, api.sends)
	}
	telegramCheckQuestion(t, s, api, "사람 선택", maestro)
	if err := s.Answer(ctx, ref, "A로 진행", "human"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 1 || telegramSent(api, "🧭 g/t") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsOlderEscalate(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramAsked(t, s)
	telegramEscalate(t, s)
	ctx := context.Background()
	if err := s.Answer(ctx, ref, "A로 진행", "human"); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := seedRun(t, s, "implement", 1)
	if err := s.FinishRun(ctx, id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "B 질문", MaxAttempts: 1})
	if err := s.AppendEvent(ctx, id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil {
		t.Fatal(err)
	}
	telegramCheckQuestion(t, s, api, "B 질문", id)
	if strings.Contains(api.sends[0]["text"].(string), "사람 선택") {
		t.Fatal(api.sends)
	}
}

func TestTelegramAskedEscalateKeepsLimit(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, blocking := telegramAsked(t, s)
	maestro := telegramEscalate(t, s)
	ctx := context.Background()
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 1 {
		t.Fatal(err, api.sends)
	}
	telegramCheckQuestion(t, s, api, "사람 선택", maestro)
	if err := s.Answer(ctx, ref, "A로 진행", "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.notify(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 2 || !telegramSent(api, "🧭 g/t Maestro 한도 도달") || telegramSent(api, "🧭 g/t\n") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsBlocked(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "⛔") || telegramSent(api, "❓") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsRetry(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ref, _ := telegramGateBlocked(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"retry"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || telegramSent(api, "⛔") || telegramSent(api, "❓") {
		t.Fatal(err, api.sends)
	}
	if err := s.Retry(ctx, ref, "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || len(api.sends) != 0 {
		t.Fatal(err, api.sends)
	}
	yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("decision:g/t:%d", id))
	if err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsBlockedEscalate(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsNewBlock(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	ctx := context.Background()
	id := seedRun(t, s, "implement", 2)
	if err := s.FinishRun(ctx, id, "failed", graph.ReviewRejected, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(ctx, s); err != nil || telegramSent(api, "⛔") {
		t.Fatal(err, api.sends)
	}
}

func TestTelegramQuestionCarriesEscalateReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, question string
		count          int
	}{
		{"escalate", "사람 선택", 1},
		{"limit", "어느 쪽?\n질문 원문", 2},
		{"gate_failed", "", 2},
		{"later reply", "어느 쪽?\n질문 원문", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ctx := context.Background()
			last, maestro := telegramQuestionCase(t, s, tc.name)
			if err := b.notify(ctx, s); err != nil {
				t.Fatal(err)
			}
			if len(api.sends) != tc.count {
				t.Fatal(api.sends)
			}
			if tc.question != "" {
				telegramCheckQuestion(t, s, api, tc.question, last)
			} else if !telegramSent(api, "⛔ T-4 | task\ngate_failed") || !telegramSent(api, "🧭 g/t\n사람 선택") {
				t.Fatal(api.sends)
			}
			if telegramSent(api, "🧭 g/t") != (tc.name == "limit" || tc.name == "gate_failed") {
				t.Fatal(api.sends)
			}
			if tc.name == "limit" && !telegramSent(api, "🧭 g/t Maestro 한도 도달") {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes != (tc.name == "gate_failed") {
				t.Fatal(yes, err)
			}
			if err := b.notify(ctx, s); err != nil || len(api.sends) != tc.count {
				t.Fatal(err, api.sends)
			}
		})
	}
}

func TestTelegramQuestionWaitsForConsistentMaestro(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		limit, readBefore bool
		count             int
	}{
		{"completion before runs", false, false, 1},
		{"completion after runs", false, true, 1},
		{"limit while running", true, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			last := telegramChangedQuestion(t, s, tc.limit, tc.readBefore)
			ctx := context.Background()
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("input:g/t:%d", last)); err != nil || yes {
				t.Fatal(yes, err)
			}
			for range 2 {
				if err := b.notify(ctx, s); err != nil || len(api.sends) != tc.count {
					t.Fatal(err, api.sends)
				}
			}
			telegramCheckQuestion(t, s, api, "사람 선택", last)
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", last)); err != nil || yes {
				t.Fatal(yes, err)
			}
		})
	}
}

// Finish the Maestro run after the notice snapshot, on either side of the run
// read. This is the boundary between telegramCandidates and telegramTaskNotices.
func telegramChangedQuestion(t *testing.T, s *store.Store, limit, readBefore bool) int64 {
	ctx := context.Background()
	ref, blocking := telegramAsked(t, s)
	id := seedRun(t, s, "maestro", 1)
	if limit {
		if err := s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot store.MaestroNotice
	if len(notices) != 0 {
		snapshot = notices[0]
	}
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := telegramTaskNotices(ctx, s, task, runs, false, snapshot)
	if err != nil || len(pending) != 0 {
		t.Fatal("running Maestro must not fix a question key", pending, err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"사람 선택"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !readBefore {
		runs, err = s.Runs(ctx, ref, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	pending, err = telegramTaskNotices(ctx, s, task, runs, false, snapshot)
	if err != nil || len(pending) != 0 {
		t.Fatal("stale question must not become a sent key", pending, err)
	}
	return id
}

func telegramCheckQuestion(t *testing.T, s *store.Store, api *telegramFixture, question string, last int64) {
	want := "❓ T-4 | task\n" + question + "\n이 메시지에 답장하면 답변으로 기록됩니다"
	if api.sends[0]["text"] != want || !telegramQuestion(api, "❓ T-4 | task") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(context.Background(), fmt.Sprintf("input:g/t:%d", last)); err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func telegramQuestionCase(t *testing.T, s *store.Store, name string) (int64, int64) {
	ctx := context.Background()
	var last int64
	if name == "gate_failed" {
		_, last = telegramGateBlocked(t, s)
	} else {
		_, last = telegramAsked(t, s)
	}
	if name == "limit" {
		if err := s.AppendEvent(ctx, last, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
	} else {
		last = telegramEscalate(t, s)
	}
	maestro := last
	if name == "later reply" {
		last = seedRun(t, s, "maestro", 1)
		if err := s.FinishRun(ctx, last, "succeeded", "", `{"action":"reply","text":"지시 확인"}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return last, maestro
}

func TestTelegramSendsOnMaestroLimit(t *testing.T) {
	t.Parallel()
	t.Run("note on blocking run", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		_, id := telegramAsked(t, s)
		ctx := context.Background()
		if err := s.AppendEvent(ctx, id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := b.notify(ctx, s); err != nil || !telegramQuestion(api, "❓ T-4 | task") {
			t.Fatal(err, api.sends)
		}
	})
	t.Run("merged gate note on outer merge", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		telegramMergedGate(t, s, "merge")
		if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") {
			t.Fatal(err, api.sends)
		}
	})
	t.Run("merged gate note on inner gate", func(t *testing.T) {
		b, s, api := newTelegramTest(t)
		telegramBind(t, b, s)
		telegramMergedGate(t, s, "gate")
		// A limit on any Task run at or after the blocking run hands over,
		// including the nested gate after its outer merge.
		if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-4 | task") || telegramSent(api, "❓") {
			t.Fatal(err, api.sends)
		}
	})
}

func telegramMergedGate(t *testing.T, s *store.Store, noted string) {
	telegramGateBlocked(t, s)
	ctx := context.Background()
	mergeID := seedRun(t, s, "merge", 1)
	gateID := seedRun(t, s, "gate", 1)
	if err := s.FinishRun(ctx, gateID, "failed", graph.MergedGateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	notedID := mergeID
	if noted == "gate" {
		notedID = gateID
	}
	if err := s.AppendEvent(ctx, notedID, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func telegramSent(api *telegramFixture, prefix string) bool {
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func telegramQuestion(api *telegramFixture, prefix string) bool {
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, prefix) && send["reply_markup"] != nil {
			return true
		}
	}
	return false
}

func telegramQuestionID(api *telegramFixture) int64 {
	for i, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, "❓") {
			return int64(i + 1)
		}
	}
	return 0
}
