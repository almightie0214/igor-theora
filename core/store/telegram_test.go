package store

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTelegramRunRequestLookup(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	for _, m := range []TelegramMessage{
		{Key: "request:g/t:123", ChatID: 42, MessageID: 7, Task: ref},
		{Key: "input:g/t:123", ChatID: 42, MessageID: 8, Task: ref},
		{Key: "request:g/t:124", ChatID: 42, Task: ref},
		{Key: "request:g/t:bad", ChatID: 42, MessageID: 9, Task: ref},
		{Key: "blocked:g/t:123:abc", ChatID: 42, MessageID: 10, Task: ref},
	} {
		if err := s.SaveTelegramMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		chat, message     int64
		request, question bool
	}{
		{42, 7, true, false}, {42, 8, false, true}, {99, 7, false, false}, {42, 0, false, false}, {42, 9, false, false}, {42, 10, false, false},
	} {
		got, seq, found, err := s.TelegramRunRequest(ctx, tc.chat, tc.message)
		if err != nil || found != tc.request || (found && (got.GoalID != ref.GoalID || got.ID != ref.ID || seq != 123)) {
			t.Fatal(tc, got, seq, found, err)
		}
		got, found, err = s.TelegramQuestion(ctx, tc.chat, tc.message)
		if err != nil || found != tc.question || (found && (got.GoalID != ref.GoalID || got.ID != ref.ID)) {
			t.Fatal(tc, got, found, err)
		}
	}
}

func TestTelegramMessageKeysAndChatLookup(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	for _, m := range []TelegramMessage{
		{Key: "input:g/t:1", ChatID: 42, MessageID: 7, Task: ref, SentAt: time.Now()},
		{Key: "blocked:g/t:1:abc", ChatID: 42, MessageID: 8, Task: ref, SentAt: time.Now()},
		{Key: "goal:g", ChatID: 42, SentAt: time.Now()},
		{Key: "input:g/t:1", ChatID: 99, MessageID: 7, Task: ref, SentAt: time.Now()},
	} {
		if err := s.SaveTelegramMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		chat, msg int64
		want      bool
	}{{42, 7, true}, {99, 7, false}, {42, 8, false}, {42, 0, false}} {
		got, found, err := s.TelegramQuestion(ctx, tc.chat, tc.msg)
		if err != nil || found != tc.want {
			t.Fatal(got, found, err)
		}
		if found && (got.GoalID != "g" || got.ID != "t") {
			t.Fatal(got)
		}
	}
	for _, key := range []string{"input:g/t:1", "goal:g", "missing"} {
		yes, err := s.HasTelegramMessage(ctx, key)
		if err != nil || yes != (key != "missing") {
			t.Fatal(key, yes, err)
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM telegram_messages").Scan(&count); err != nil || count != 3 {
		t.Fatal(count, err)
	}
}

func TestMaestroNoticesIncludeAnsweredQuestion(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, ref, "Proceed\nDetails", "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"answer","text":"Proceed\nDetails"}`, Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	notices, err := s.MaestroNotices(ctx, ref.GoalID)
	if err != nil || len(notices) != 1 {
		t.Fatal(notices, err)
	}
	n := notices[0]
	if n.Action != "answer" || n.Text != "Proceed\nDetails" || n.RunID != id || n.Task.GoalID != ref.GoalID || n.Task.ID != ref.ID {
		t.Fatal(n)
	}
}
