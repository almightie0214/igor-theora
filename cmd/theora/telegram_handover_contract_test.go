package main

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func caseTelegramWaitsForMaestroHandover(t *testing.T) {
	testHome(t)
	t.Run("needs_input without maestro", telegramWaitsNeedsInput)
	t.Run("needs_input answer", telegramWaitsAnswer)
	t.Run("needs_input escalate", telegramWaitsEscalate)
	t.Run("needs_input escalate answered outside Telegram", telegramWaitsOutsideAnswer)
	t.Run("needs_input limit after older escalate", telegramWaitsOlderEscalate)
	t.Run("blocked without maestro", telegramWaitsBlocked)
	t.Run("blocked retry", telegramWaitsRetry)
	t.Run("blocked escalate", telegramWaitsBlockedEscalate)
	t.Run("new blocking run waits again", telegramWaitsNewBlock)
	t.Run("human then designer", telegramDesignerAfterHuman)
	t.Run("running tell escalate", telegramRunningTellEscalate)
	t.Run("screen role names", telegramScreenRoleNames)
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

func telegramCheckQuestion(t *testing.T, s *store.Store, api *telegramFixture, question string, last int64) {
	want := "❓ T-5 | task\n" + question + "\n이 메시지에 답장하면 답변으로 기록됩니다"
	if api.sends[0]["text"] != want || !telegramQuestion(api, "❓ T-5 | task") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(context.Background(), fmt.Sprintf("input:g/t:%d", last)); err != nil || !yes {
		t.Fatal(yes, err)
	}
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

func telegramSent(api *telegramFixture, prefix string) bool {
	for _, send := range api.sends {
		text, _ := send["text"].(string)
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func telegramWaitsAnswer(t *testing.T) {
	testHome(t)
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
	if len(api.sends) != 0 {
		t.Fatal(api.sends)
	}
	yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("decision:g/t:%d", id))
	if err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsBlocked(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "⛔") || telegramSent(api, "❓") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsBlockedEscalate(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramGateBlocked(t, s)
	telegramEscalate(t, s)
	if err := b.notify(context.Background(), s); err != nil || !telegramSent(api, "⛔ T-5 | task") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsEscalate(t *testing.T) {
	testHome(t)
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
	if telegramSent(api, "🧭 T-5 | task") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramWaitsNeedsInput(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	if err := b.notify(context.Background(), s); err != nil || telegramSent(api, "❓") || telegramSent(api, "⛔") {
		t.Fatal(err, api.sends)
	}
}

func telegramWaitsNewBlock(t *testing.T) {
	testHome(t)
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

func telegramWaitsOlderEscalate(t *testing.T) {
	testHome(t)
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

func telegramWaitsOutsideAnswer(t *testing.T) {
	testHome(t)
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
	if len(api.sends) != 1 || telegramSent(api, "🧭 T-5 | task") {
		t.Fatal(api.sends)
	}
	if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", maestro)); err != nil || yes {
		t.Fatal(yes, err)
	}
}

func telegramDesignerAfterHuman(t *testing.T) {
	testHome(t)
	for _, tc := range []struct{ question, limit bool }{{true, false}, {true, true}, {false, false}, {false, true}} {
		t.Run(fmt.Sprintf("question=%t/limit=%t", tc.question, tc.limit), func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			var blocking int64
			if tc.question {
				_, blocking = telegramAsked(t, s)
			} else {
				_, blocking = telegramGateBlocked(t, s)
			}
			telegramEscalate(t, s)
			designer := noticeDesignerEscalate(t, s)
			ctx := t.Context()
			if tc.limit {
				if err := s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := b.notify(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			want := 1
			if tc.limit {
				want++
			}
			if len(api.sends) != want {
				t.Fatal(api.sends)
			}
			if tc.question {
				telegramCheckQuestion(t, s, api, "어느 쪽?\n질문 원문", designer)
			} else if !telegramSent(api, "⛔ T-5 | task") {
				t.Fatal(api.sends)
			}
			if tc.limit && !telegramSent(api, "🧭 T-5 | task"+lang.Text(lang.Current(), " 조율자 한도 도달")) {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", designer)); err != nil || yes {
				t.Fatal(yes, err)
			}
		})
	}
}

func telegramScreenRoleNames(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, tc := range []struct{ code, implementer, merger string }{
		{"ko", "구현자", "조율자"},
		{"en", "Implementer", "Maestro"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			designOK(t, lang.Save(home, tc.code))
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ref, blocking := telegramAsked(t, s)
			designOK(t, s.AppendEvent(t.Context(), blocking, "note", `{"maestro":"limit reached"}`, time.Now()))
			designOK(t, b.notify(t.Context(), s))
			if !telegramSent(api, "🧭 T-5 | task"+lang.Text(tc.code, " 조율자 한도 도달")) || strings.Contains(strings.Join(telegramTexts(api), "\n"), "Maestro 한도 도달") {
				t.Fatal(api.sends)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.Answer})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			seedRun(t, s, "implement", 2)
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g2","title":"goal","spec":"spec","tasks":[{"id":"merge","title":"merge","spec":"spec","touches":["m.txt"]}]}`))
			designOK(t, err)
			designOK(t, s.AddGoal(t.Context(), goal, tasks, edges))
			mergeRef := graph.TaskRef{GoalID: "g2", ID: "merge"}
			transitionTask(t, s, mergeRef, graph.Event{Kind: graph.AttemptStarted})
			_, err = s.StartRun(t.Context(), store.Run{GoalID: "g2", TaskID: "merge", Attempt: 1, Round: 2, Stage: "merge", StartedAt: time.Now()})
			designOK(t, err)
			status, err := telegramStatus(t.Context(), s, b.project, time.Now())
			designOK(t, err)
			implementer, merger := consoleRoleName(tc.code, "implement"), consoleRoleName(tc.code, "merge")
			if implementer != tc.implementer || merger != tc.merger || !strings.Contains(status, tc.implementer+" r2") || !strings.Contains(status, tc.merger+" r2") || strings.Contains(status, " implement ") || strings.Contains(status, " merge ") {
				t.Fatal(status, implementer, merger)
			}
		})
	}
}

func telegramTexts(api *telegramFixture) []string {
	texts := []string{}
	for _, send := range api.sends {
		texts = append(texts, fmt.Sprint(send["text"]))
	}
	return texts
}

func telegramRunningTellEscalate(t *testing.T) {
	testHome(t)
	for _, to := range []string{"human", "", "designer"} {
		t.Run(to, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			seedRun(t, s, "implement", 1)
			ctx := t.Context()
			if err := s.Tell(ctx, ref, "선택을 확인해 주세요", "human"); err != nil {
				t.Fatal(err)
			}
			id := seedRun(t, s, "maestro", 1)
			result := `{"action":"escalate","reason":"Choose"}`
			if to != "" {
				result = fmt.Sprintf(`{"action":"escalate","to":%q,"reason":"Choose"}`, to)
			}
			if err := s.FinishRun(ctx, id, "succeeded", "", result, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := b.notify(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			want := 1
			if to == "designer" {
				want = 0
			}
			if len(api.sends) != want || want == 1 && api.sends[0]["text"] != "🧭 T-5 | task\nChoose" {
				t.Fatal(api.sends)
			}
			if yes, err := s.HasTelegramMessage(ctx, fmt.Sprintf("maestro:g/t:%d", id)); err != nil || yes != (want == 1) {
				t.Fatal(yes, err)
			}
		})
	}
}

func telegramWaitsRetry(t *testing.T) {
	testHome(t)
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
