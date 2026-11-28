package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseConsoleDesignStop(t *testing.T) {
	testHome(t)
	dir, s, c, h := writeConsole(t)
	ctx := context.Background()
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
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
	// Historical chat-level registration has no live writer.
	compareSQL(t, compareDB(t, dir), `UPDATE design_chats SET goal_id='registered',registered_at=? WHERE id=?`, c.now().UTC().Format(time.RFC3339), registered)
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
		if _, _, err := s.SaveDesignTurnDraft(ctx, chat, turn, "", []byte(issueSpec), c.now()); !errors.Is(err, store.ErrDesignTurnNotPending) {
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
	t.Run("waiting inputs unaffected", testConsoleDesignStopQueue)
}

func consoleDesignRunningQueue(t *testing.T, s *store.Store, c *consoleControl) (store.DesignDelivery, store.DesignDelivery, store.DesignDelivery) {
	ctx, at := context.Background(), c.now()
	running, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "active"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	running, err = s.ClaimDesignQueue(ctx, running.ChatID, running.ID, running.EditVersion, run, at)
	designOK(t, err)
	queued, err := s.AcceptDesignTurn(ctx, running.ChatID, store.DesignTurnInput{Text: "waiting", Mode: "queue", RequestID: "queue-id"}, at)
	designOK(t, err)
	steer, err := s.AcceptDesignTurn(ctx, running.ChatID, store.DesignTurnInput{Text: "interrupt", Mode: "steer", RequestID: "steer-id"}, at)
	designOK(t, err)
	state, err := s.DesignInputState(ctx, running.ChatID)
	if err != nil || running.Delivery != "running" || running.RunID != run || queued.Delivery != "queued" || steer.Delivery != "steer" || state.QueuePaused || state.CurrentRun != run {
		t.Fatal("queue setup", running, queued, steer, state, err)
	}
	return running, queued, steer
}

func testConsoleDesignHold(t *testing.T) {
	testHome(t)
	project, s, c, h := writeConsole(t)
	ctx := context.Background()
	running, queued, steer := consoleDesignRunningQueue(t, s, c)
	wakes := 0
	c.wakeEngine = func(path, wake string) {
		if path != project || wake != "127.0.0.1:1" {
			t.Errorf("wrong wake target %q %q", path, wake)
		}
		wakes++
	}
	before, err := s.DesignDeliveries(ctx, steer.ChatID)
	designOK(t, err)
	body := func(chat, turn, version int64) string {
		return fmt.Sprintf(`{"chat":%d,"turn":%d,"edit_version":%d}`, chat, turn, version)
	}
	for _, tc := range []struct {
		name, body string
		code       int
	}{
		{"run bound", body(running.ChatID, running.ID, running.EditVersion), 409},
		{"already queued", body(queued.ChatID, queued.ID, queued.EditVersion), 409},
		{"unknown field", fmt.Sprintf(`{"chat":%d,"turn":%d,"edit_version":%d,"extra":true}`, steer.ChatID, steer.ID, steer.EditVersion), 400},
		{"missing chat", body(steer.ChatID+99999, steer.ID, steer.EditVersion), 404},
	} {
		if !t.Run(tc.name, func(t *testing.T) {
			out := consolePost(h, "/design/queue/hold", tc.body)
			designStatus(t, out, tc.code, "")
			after, err := s.DesignDeliveries(ctx, steer.ChatID)
			if err != nil || !reflect.DeepEqual(before, after) || wakes != 0 {
				t.Fatal("rejected hold changed state", after, err, wakes)
			}
		}) {
			t.FailNow()
		}
	}
	request := body(steer.ChatID, steer.ID, steer.EditVersion)
	out := consolePost(h, "/design/queue/hold", request)
	designStatus(t, out, 200, "")
	var got map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &got))
	input, ok := got["input"].(map[string]any)
	if !ok {
		t.Fatal("hold response missing input", got)
	}
	fields := []any{got["chat"], got["turn"], input["id"], input["delivery"], input["edit_version"], input["text"], input["request_id"], wakes}
	want := []any{float64(steer.ChatID), float64(steer.ID), float64(steer.ID), "queued", float64(steer.EditVersion + 1), steer.Text, steer.RequestID, 1}
	if !reflect.DeepEqual(fields, want) {
		t.Fatal("hold response", got, wakes)
	}
	repeat := consolePost(h, "/design/queue/hold", request)
	designStatus(t, repeat, 200, "")
	var again map[string]any
	designOK(t, json.Unmarshal(repeat.Body.Bytes(), &again))
	if !reflect.DeepEqual(got, again) || wakes != 2 {
		t.Fatal("hold retry", got, again, wakes)
	}
	designStatus(t, consolePost(h, "/design/queue/hold", body(steer.ChatID, steer.ID, steer.EditVersion+1)), 409, "")
	after, err := s.DesignDeliveries(ctx, steer.ChatID)
	before[2].Delivery = "queued"
	before[2].EditVersion++
	if err != nil || !reflect.DeepEqual(before, after) || wakes != 2 {
		t.Fatal("hold state", after, err, wakes)
	}
}

func testConsoleDesignStopQueue(t *testing.T) {
	testHome(t)
	_, s, c, h := writeConsole(t)
	ctx := context.Background()
	running, queued, steer := consoleDesignRunningQueue(t, s, c)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	body := fmt.Sprintf(`{"chat":%d,"turn":%d}`, running.ChatID, running.ID)
	out := consolePost(h, "/design/stop", body)
	designStatus(t, out, 200, fmt.Sprintf(`"turn":%d`, running.ID))
	designStatus(t, out, 200, fmt.Sprintf(`"chat":%d`, running.ChatID))
	state, err := s.DesignInputState(ctx, running.ChatID)
	if err != nil || state.QueuePaused || state.CurrentRun != running.RunID || wakes != 1 {
		t.Fatal("stop state", state, err, wakes)
	}
	rows, err := s.DesignDeliveries(ctx, running.ChatID)
	if err != nil || len(rows) != 3 {
		t.Fatal("stop deliveries", rows, err)
	}
	stopped := []string{rows[0].Error, rows[0].Delivery}
	if !reflect.DeepEqual(stopped, []string{store.DesignTurnStopped, "done"}) || !reflect.DeepEqual(rows[1:], []store.DesignDelivery{queued, steer}) {
		t.Fatal("stop deliveries", rows)
	}
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", running.ChatID))
	chat := detail["chat"].(map[string]any)
	turns := detail["turns"].([]any)
	if chat["queue_paused"] != false || chat["stopping"] != true || len(turns) != 3 {
		t.Fatal("stop detail", detail)
	}
	for i, want := range []store.DesignDelivery{queued, steer} {
		row := turns[i+1].(map[string]any)
		fields := []any{row["id"], row["delivery"], row["edit_version"]}
		if !reflect.DeepEqual(fields, []any{float64(want.ID), want.Delivery, float64(want.EditVersion)}) {
			t.Fatal("stop waiting input", row, want)
		}
	}
}
