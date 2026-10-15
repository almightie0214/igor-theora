package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDesignStreamRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { _ = s.Close() })
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "first", at)
	other, otherTurn := newDesignChat(t, s, "second", at)
	start := func(chat, turn int64) int64 {
		run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
		designError(t, err, nil)
		_, err = s.ClaimDesignQueue(ctx, chat, turn, 0, run, at)
		designError(t, err, nil)
		return run
	}
	run, otherRun := start(chat, turn), start(other, otherTurn)
	secret := "raw-private-credential-reasoning"
	for _, kind := range []string{"model_request", "model_response", "tool_call", "tool_result", "note"} {
		payload := `{"private":"` + secret + `","call_id":"call","name":"read_file","arguments":"` + secret + `","output":"` + secret + `"}`
		designError(t, s.AppendEvent(ctx, run, kind, payload, at), nil)
	}
	for i := 0; i < 205; i++ {
		op := "append"
		if i == 0 {
			op = "begin"
		}
		payload, _ := json.Marshal(map[string]any{"design_stream": map[string]any{"request": 1, "attempt": 1, "item": 0, "kind": "reply", "op": op, "text": "조각", "reasoning": secret}, "credential": secret})
		designError(t, s.AppendEvent(ctx, run, "note", string(payload), at), nil)
	}
	designError(t, s.AppendEvent(ctx, otherRun, "note", `{}`, at), nil)
	batch, err := s.ReadDesignStream(ctx, chat, turn, run, 0)
	designError(t, err, nil)
	if !batch.Active || batch.Cursor >= batch.Latest || len(batch.Events) != 197 {
		t.Fatalf("first bounded batch: %+v", batch)
	}
	encoded, _ := json.Marshal(batch.Events)
	if strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), "arguments") {
		t.Fatal(string(encoded))
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	again, err := s.ReadDesignStream(ctx, chat, turn, run, 0)
	designError(t, err, nil)
	if !reflect.DeepEqual(batch, again) {
		t.Fatalf("reopen changed projection: %+v", again)
	}
	tail, err := s.ReadDesignStream(ctx, chat, turn, run, batch.Cursor)
	designError(t, err, nil)
	if len(tail.Events) != 10 || tail.Cursor != tail.Latest || tail.Events[0].Seq <= batch.Cursor {
		t.Fatalf("tail %+v", tail)
	}
	empty, err := s.ReadDesignStream(ctx, chat, turn, run, tail.Cursor)
	designError(t, err, nil)
	if empty.Cursor != tail.Cursor || len(empty.Events) != 0 {
		t.Fatal(empty)
	}
	t.Run("cursor and ownership", func(t *testing.T) {
		cases := []struct {
			chat, turn, run, cursor int64
			want                    error
		}{
			{other, turn, run, 0, ErrDesignTurnChatMismatch},
			{chat, turn, otherRun, 0, ErrDesignStreamRun},
			{chat, 999999, run, 0, sql.ErrNoRows},
			{chat, turn, run, -1, ErrDesignStreamCursor},
			{chat, turn, run, tail.Latest + 1, ErrDesignStreamCursor},
		}
		for _, tc := range cases {
			_, err = s.ReadDesignStream(ctx, tc.chat, tc.turn, tc.run, tc.cursor)
			designError(t, err, tc.want)
		}
	})
	t.Run("stop and cancellation", func(t *testing.T) {
		designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
		stopped, err := s.ReadDesignStream(ctx, chat, turn, run, tail.Cursor)
		designError(t, err, nil)
		if stopped.Active {
			t.Fatal("stopped turn is active")
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = s.ReadDesignStream(canceled, chat, turn, run, 0)
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestDesignStreamReadUnlinked(t *testing.T) {
	s := newStore(t)
	chat, turn := newDesignChat(t, s, "unlinked", designAt())
	ctx := context.Background()
	_, err := s.ReadDesignStream(ctx, chat, turn, 999, 0)
	designError(t, err, ErrDesignStreamRun)
	designError(t, s.SetDesignTurnRun(ctx, turn, 999), nil)
	_, err = s.ReadDesignStream(ctx, chat, turn, 999, 0)
	designError(t, err, ErrDesignStreamRun)
}

func TestDesignStreamReadProjectionFields(t *testing.T) {
	for _, payload := range []string{
		`{"request":1,"attempt":1,"kind":"reasoning","op":"append","text":"private"}`,
		`{"request":1,"attempt":1,"kind":"reply","op":"unknown","text":"private"}`,
		`{"request":0,"attempt":1,"kind":"reply","op":"append","text":"private"}`,
		`not json`,
	} {
		if _, ok := designStreamEvent(1, "note", payload); ok {
			t.Fatal(payload)
		}
	}
	for _, op := range []string{"begin", "append", "reset", "end", "truncated"} {
		e, ok := designStreamEvent(7, "note", `{"request":1,"attempt":2,"item":3,"kind":"reply","op":"`+op+`","text":"safe","provider":"codex","model":"selected","call_id":"private","name":"private"}`)
		if !ok || e.Seq != 7 || e.CallID != "" || e.Name != "" {
			t.Fatal(e, ok)
		}
		if (e.Text != "" && op != "append") || (e.Model != "" && op != "begin") {
			t.Fatal(e)
		}
	}
}
