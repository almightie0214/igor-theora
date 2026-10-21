package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestTelegramChatLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	})
	// A write attempt must fail immediately rather than wait for the other writer.
	if _, err := s.db.Exec("PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	var want int64
	for _, tc := range []struct {
		name   string
		create bool
		locked bool
	}{
		{"missing", true, false},
		{"existing", false, false},
		{"writer_locked", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before, after int
			if err := other.db.QueryRow("PRAGMA data_version").Scan(&before); err != nil {
				t.Fatal(err)
			}
			var tx *sql.Tx
			if tc.locked {
				tx, err = other.db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				if _, err := tx.Exec("UPDATE design_chats SET id=id WHERE kind='telegram'"); err != nil {
					t.Fatal(err)
				}
			}
			id, err := s.TelegramChat(context.Background(), "sandbox", nil, designAt())
			if tx != nil {
				if err := tx.Rollback(); err != nil {
					t.Fatal(err)
				}
			}
			if err != nil || id <= 0 {
				t.Fatal(id, err)
			}
			if tc.create {
				want = id
			}
			if id != want {
				t.Fatalf("chat id = %d, want %d", id, want)
			}
			var count int
			if err := other.db.QueryRow("SELECT count(*) FROM design_chats WHERE kind='telegram'").Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			if err := other.db.QueryRow("PRAGMA data_version").Scan(&after); err != nil {
				t.Fatal(err)
			}
			if (after != before) != tc.create {
				t.Fatalf("data_version %d -> %d, want commit = %t", before, after, tc.create)
			}
		})
	}
	checkTelegramChatKind(t, s, want)
}

// The Telegram chat is its own kind and keeps receiving queue inputs, and the
// ask queries answer for every chat, not only one chat kind.
func checkTelegramChatKind(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	var kind, title string
	designError(t, s.db.QueryRow(`SELECT kind,title FROM design_chats WHERE id=?`, chat).Scan(&kind, &title), nil)
	if kind != "telegram" || title != "Telegram" {
		t.Fatalf("kind = %q, title = %q", kind, title)
	}
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 1, "Telegram question", "", "sandbox", nil, at)
	designError(t, err, nil)
	general, generalTurn := newDesignChat(t, s, "ordinary chat", at)
	chats, err := s.DesignChats(ctx)
	designError(t, err, nil)
	if len(chats) != 2 {
		t.Fatalf("chats = %+v", chats)
	}
	telegramRun := askRun(t, s, turn, 1, at)
	generalRun := askRun(t, s, generalTurn, 1, at)
	asks, err := s.PendingAssistantAsks(ctx, at)
	designError(t, err, nil)
	if len(asks) != 2 || asks[0].RunID != telegramRun || asks[1].RunID != generalRun {
		t.Fatalf("asks = %+v", asks)
	}
	for _, run := range []int64{telegramRun, generalRun} {
		if active, err := s.AssistantRunActive(ctx, run); err != nil || !active {
			t.Fatalf("run %d active = %t, %v", run, active, err)
		}
	}
	if general == chat {
		t.Fatal("general input landed in the Telegram chat")
	}
	checkAskReadsByRun(t, s, at)
	checkBlockedReadsByRun(t, s, at)
}

// An ask is a pending request only while its design run is running.
func checkAskReadsByRun(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 2, "ask after finish", "", "sandbox", nil, at)
	designError(t, err, nil)
	run := askRun(t, s, turn, 2, at)
	if err := s.FinishRun(ctx, run, "succeeded", "", "", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	asks, err := s.PendingAssistantAsks(ctx, at)
	designError(t, err, nil)
	for _, ask := range asks {
		if ask.RunID == run {
			t.Fatalf("finished run ask = %+v", ask)
		}
	}
	if len(asks) != 2 {
		t.Fatalf("asks = %+v", asks)
	}
}

// A run linked to two turns still reports each blocked note once, in seq order.
func checkBlockedReadsByRun(t *testing.T, s *Store, at time.Time) {
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	for _, note := range []string{"first", "second"} {
		designError(t, s.AppendEvent(ctx, run, "note", fmt.Sprintf(`{"assistant_blocked":{"source":%q}}`, note), at), nil)
	}
	for _, message := range []int64{3, 4} {
		turn, err := s.AcceptAssistantTelegram(ctx, 42, message, "blocked turns", "", "sandbox", nil, at)
		designError(t, err, nil)
		designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	}
	events, err := s.AssistantBlockedEvents(ctx)
	designError(t, err, nil)
	if len(events) != 2 || events[0].Payload == events[1].Payload || events[0].Seq >= events[1].Seq || events[0].RunID != run {
		t.Fatalf("blocked events = %+v", events)
	}
}

// askRun links the turn to an open design run and appends one pending ask.
func askRun(t *testing.T, s *Store, turn, seq int64, at time.Time) int64 {
	ctx := context.Background()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	payload := fmt.Sprintf(`{"assistant_ask":{"seq":%d,"at":%q,"kind":"run","reason":"r"}}`, seq, timestamp(at))
	designError(t, s.AppendEvent(ctx, run, "note", payload, at), nil)
	return run
}
