package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

const consoleChoiceCard = `{"title":"방식 선택","description":" 원문 \n","options":[{"id":"a","label":"첫째"},{"id":"b","label":"둘째"}],"recommended":"a"}`

func consoleChoice(t *testing.T, s *store.Store, c *consoleControl, h http.Handler) (designAccepted, designAccepted) {
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "ask", "accepts_choices": true}, 200)
	queued := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "queued", "mode": "queue", "request_id": "waiting"}, 200)
	run, err := s.StartRun(context.Background(), store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AnswerDesignTurn(context.Background(), first.Turn, run, "결정해 주세요", store.DesignTurnMeta{Decision: json.RawMessage(consoleChoiceCard)}, c.now()); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishRun(context.Background(), run, "succeeded", "", "null", store.Usage{}, c.now()); err != nil {
		t.Fatal(err)
	}
	return first, queued
}

func TestConsoleDesignChoiceModelObject(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("array queried catalog")
		return consoleModelList{}, nil
	}
	first, _ := consoleChoice(t, s, c, h)
	before, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"chat": first.Chat, "source_turn_id": first.Turn, "option_id": "a", "request_id": "answer-array", "model": json.RawMessage(`[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]`)}
	postDesignInput(t, h, "/design/choice/answer", body, 400)
	after, err := s.DesignDeliveries(context.Background(), first.Chat)
	state, _, stateErr := s.DesignChat(context.Background(), first.Chat)
	if err != nil || stateErr != nil || !reflect.DeepEqual(before, after) || state.PendingChoiceID != first.Turn {
		t.Fatal(before, after, state, err, stateErr)
	}
}

func TestConsoleDesignChoiceCapability(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	for _, flag := range []any{nil, false, true} {
		body := map[string]any{"text": "capability"}
		if flag != nil {
			body["accepts_choices"] = flag
		}
		accepted := postDesignInput(t, h, "/design/send", body, 200)
		rows, err := s.DesignDeliveries(context.Background(), accepted.Chat)
		want := flag == true
		if err != nil || len(rows) != 1 || rows[0].AcceptsChoices != want || accepted.Input["accepts_choices"] != want {
			t.Fatal(flag, rows, accepted, err)
		}
		api := designRead(t, h, fmt.Sprintf("/api/design/%d", accepted.Chat))
		if api["turns"].([]any)[0].(map[string]any)["accepts_choices"] != want {
			t.Fatal(api)
		}
	}
}

func TestConsoleDesignChoiceAnswer(t *testing.T) {
	for _, option := range []bool{false, true} {
		t.Run(fmt.Sprint(option), func(t *testing.T) {
			t.Parallel()
			_, s, c, h := writeConsole(t)
			c.wakeSettings = func(string) {}
			first, queued := consoleChoice(t, s, c, h)
			path := fmt.Sprintf("/api/design/%d", first.Chat)
			api := designRead(t, h, path)
			if api["chat"].(map[string]any)["pending_choice"] != float64(first.Turn) {
				t.Fatal(api)
			}
			postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "blocked"}, 409)
			edit := designQueueBody(first.Chat, queued.Turn, 0)
			edit["text"] = "blocked"
			postDesignInput(t, h, "/design/queue/edit", edit, 409)
			postDesignInput(t, h, "/design/queue/now", designQueueBody(first.Chat, queued.Turn, 0), 409)
			postDesignInput(t, h, "/design/queue/cancel", designQueueBody(first.Chat, queued.Turn, 0), 200)
			postDesignInput(t, h, "/design/queue/cancel", designQueueBody(first.Chat, queued.Turn, 0), 200)
			raw := "  초안삭제 r1\n user original  "
			body := map[string]any{"chat": first.Chat, "source_turn_id": first.Turn, "request_id": "answer", "text": raw, "accepts_choices": true}
			if option {
				delete(body, "text")
				body["option_id"] = "b"
			}
			invalid := map[string]any{"chat": first.Chat, "source_turn_id": first.Turn, "request_id": "invalid", "option_id": "absent"}
			postDesignInput(t, h, "/design/choice/answer", invalid, 400)
			invalid["option_id"] = "a"
			invalid["text"] = "both"
			postDesignInput(t, h, "/design/choice/answer", invalid, 400)
			delete(invalid, "text")
			invalid["source_turn_id"] = queued.Turn
			postDesignInput(t, h, "/design/choice/answer", invalid, 409)
			foreign := postDesignInput(t, h, "/design/send", map[string]any{"text": "foreign"}, 200)
			invalid["chat"] = foreign.Chat
			invalid["source_turn_id"] = first.Turn
			postDesignInput(t, h, "/design/choice/answer", invalid, 409)
			accepted := postDesignInput(t, h, "/design/choice/answer", body, 200)
			retry := postDesignInput(t, h, "/design/choice/answer", body, 200)
			if retry.Turn != accepted.Turn || retry.Input["kind"] != "answer" || retry.Input["source_turn_id"] != float64(first.Turn) || retry.Input["delivery"] != "ready" {
				t.Fatal(retry)
			}
			body["request_id"] = "late"
			postDesignInput(t, h, "/design/choice/answer", body, 409)
			_, turns, err := s.DesignChat(context.Background(), first.Chat)
			if err != nil || len(turns) != 3 || string(turns[0].Decision) != consoleChoiceCard || !turns[2].AcceptsChoices {
				t.Fatal(turns, err)
			}
			want := raw
			if option {
				want = "option: b"
			}
			expected := fmt.Sprintf("# Choice answer · source %d\n%s\n\n# Question\n%s", first.Turn, want, consoleChoiceCard)
			if turns[2].Text != expected {
				t.Fatal(turns[2].Text, expected)
			}
			api = designRead(t, h, path)
			if api["chat"].(map[string]any)["pending_choice"] != float64(0) {
				t.Fatal(api)
			}
		})
	}
}

func TestConsoleDesignChoiceInvalidInput(t *testing.T) {
	t.Parallel()
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first, _ := consoleChoice(t, s, c, h)
	for _, values := range []map[string]any{
		{"text": " "}, {"text": "ok", "request_id": ""}, {"text": strings.Repeat("x", 32769)},
		{"text": "ok", "mode": "queue"}, {"text": "ok", "attachments": []any{map[string]any{"name": "a.txt", "mime": "text/plain", "data": []byte("a")}}},
	} {
		body := map[string]any{"chat": first.Chat, "source_turn_id": first.Turn, "request_id": "bad"}
		for key, value := range values {
			body[key] = value
		}
		postDesignInput(t, h, "/design/choice/answer", body, 400)
	}
	rows, err := s.DesignDeliveries(context.Background(), first.Chat)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}
