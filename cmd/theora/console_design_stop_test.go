package main

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignStop(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	ctx := context.Background()
	wakes := 0
	c.wakeSettings = func(string) { wakes++ }
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stop"}, c.now())
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "other"}, c.now())
	if err != nil {
		t.Fatal(err)
	}
	completed := designDraft(t, s, issueSpec)
	_, completedRows, err := s.DesignChat(ctx, completed)
	if err != nil {
		t.Fatal(err)
	}
	registered := designDraft(t, s, issueSpec)
	if _, err := s.BeginDesignRegistration(ctx, registered, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishDesignRegistration(ctx, registered, "registered", c.now()); err != nil {
		t.Fatal(err)
	}
	t.Run("rejections leave state unchanged", func(t *testing.T) {
		for _, tc := range []struct {
			body string
			code int
			site string
		}{
			{`{}`, 400, ""}, {`{"chat":-1,"turn":1}`, 400, ""}, {`{"chat":1,"turn":0}`, 400, ""},
			{`{"chat":"bad","turn":1}`, 400, ""}, {`{"chat":1,"turn":1,"extra":true}`, 400, ""},
			{`{"chat":1,"turn":1,"padding":"` + strings.Repeat("x", 65536) + `"}`, 400, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, chat, turn+999), 404, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, chat+999, turn), 404, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, other, turn), 409, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, completed, completedRows[0].ID), 409, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, registered, turn), 409, ""},
			{fmt.Sprintf(`{"chat":%d,"turn":%d}`, chat, turn), 403, "cross-site"},
		} {
			before, rows, err := s.DesignChat(ctx, chat)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "http://localhost:1234/design/stop", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", tc.site)
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			designStatus(t, r, tc.code, "")
			after, next, err := s.DesignChat(ctx, chat)
			if err != nil || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(rows, next) || wakes != 0 {
				t.Fatal("rejection changed state", err, wakes)
			}
		}
	})
	body := fmt.Sprintf(`{"chat":%d,"turn":%d}`, chat, turn)
	designStatus(t, consolePost(h, "/design/stop", body), 200, fmt.Sprintf(`"turn":%d`, turn))
	stored, rows, err := s.DesignChat(ctx, chat)
	if err != nil || stored.Pending || rows[0].Error != store.DesignTurnStopped || rows[0].AnsweredAt.IsZero() || wakes != 1 {
		t.Fatal(stored, rows, err, wakes)
	}
	t.Run("acknowledged turn rejects draft writes", func(t *testing.T) {
		if _, err := s.SaveDesignTurnDraft(ctx, chat, turn, []byte(issueSpec), c.now()); !errors.Is(err, store.ErrDesignTurnNotPending) {
			t.Fatal(err)
		}
		current, _, err := s.DesignChat(ctx, chat)
		if err != nil || current.Revision != 0 || len(current.Draft) != 0 {
			t.Fatal(current, err)
		}
	})
	designStatus(t, consolePost(h, "/design/stop", body), 409, "")
	if wakes != 1 {
		t.Fatal(wakes)
	}
	_, others, err := s.DesignChat(ctx, other)
	if err != nil || others[0].Error != "" {
		t.Fatal(others, err)
	}
}

func testConsoleDesignStopping(t *testing.T) {
	_, s, c, h := writeConsole(t)
	ctx := context.Background()
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "linked run"}, c.now())
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(ctx, turn, run); err != nil {
		t.Fatal(err)
	}
	if err := s.StopDesignTurn(ctx, chat, turn, c.now()); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/design/%d", chat)
	check := func(want bool) {
		v := designRead(t, h, path)
		if v["chat"].(map[string]any)["stopping"] != want || v["turns"].([]any)[0].(map[string]any)["stopping"] != want {
			t.Fatal(v)
		}
	}
	check(true)
	// A newer running designer run cannot stand in for this turn's linked run.
	if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", store.Usage{}, c.now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()}); err != nil {
		t.Fatal(err)
	}
	check(false)
}
