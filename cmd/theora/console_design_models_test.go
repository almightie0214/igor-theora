package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignDefaultReads(t *testing.T) {
	for _, shown := range []bool{false, true} {
		t.Run(fmt.Sprint("shown=", shown), func(t *testing.T) {
			dir, s, _, h := assistantConsole(t)
			path := filepath.Join(dir, ".theora", "config", "theora.json")
			names := `[]`
			if shown {
				names = `["codex:catalog-only"]`
			}
			writeTestFile(t, path, `{"assistant":{"mode":"sandbox","detect_threshold":0.8},"roles":{"reviewer":{"provider":"codex","model":"catalog-only","effort":"high"}},"models":{"shown":`+names+`,"capabilities":{"codex:catalog-only":{"context_tokens":1234}}}}`)
			ctx := context.Background()
			chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "saved question"}, time.Now())
			designOK(t, err)
			designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "saved answer", store.DesignTurnMeta{Notice: store.DesignSteeredText}, time.Now()))
			for _, address := range []string{fmt.Sprintf("/api/design/%d", chat)} {
				detail := designRead(t, h, address)
				model := detail["chat"].(map[string]any)["model"]
				if shown {
					if model == nil || model.(map[string]any)["context_tokens"] != float64(1234) {
						t.Fatal(detail)
					}
				} else if model != nil {
					t.Fatal("unresolved display default must remain null", detail)
				}
				if len(detail["turns"].([]any)) != 1 || detail["turns"].([]any)[0].(map[string]any)["answer"] != "saved answer\n\n"+store.DesignSteeredText {
					t.Fatal(detail)
				}
			}
			if !shown {
				designStatus(t, designPost(h, "/design/send", 0, 0, "new input"), 400, "창을 모른다")
				designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":{"provider":"codex","model":"catalog-only","effort":"high"}}`, chat)), 400, "")
			}
			// A broken configuration cannot hide the saved design conversation either.
			writeTestFile(t, path, `{`)
			detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
			if detail["chat"].(map[string]any)["model"] != nil || len(detail["turns"].([]any)) != 1 {
				t.Fatal(detail)
			}
		})
	}
}

func TestConsoleDesignRoomModels(t *testing.T) {
	dir, s, c, h := assistantConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"assistant":{"mode":"sandbox","detect_threshold":0.8},"roles":{"reviewer":[{"provider":"codex","model":"first","effort":"high","context_tokens":9999},{"provider":"codex","model":"other","effort":"high","context_tokens":9999}]},"models":{"shown":["codex:first","codex:second"],"capabilities":{"codex:first":{"context_tokens":1234},"codex:second":{"context_tokens":2345,"reasoning_efforts":["low"],"service_tiers":[{"id":"priority","name":"Fast"}]}}}}`)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Error("room selection queried provider")
		return consoleModelList{}, nil
	}
	empty, err := s.AddDesignChat(context.Background(), "sandbox", nil, time.Now())
	designOK(t, err)
	initial := designRead(t, h, fmt.Sprintf("/api/design/%d", empty))["chat"].(map[string]any)["model"].(map[string]any)
	if initial["model"] != "first" || initial["fallback"] != nil || initial["context_tokens"] != float64(1234) {
		t.Fatal(initial)
	}
	designStatus(t, designPost(h, "/design/send", 0, 0, "first message"), 200, "")
	// The list now shows every conversation, so pick the design one by kind.
	chats, err := s.DesignChats(context.Background())
	if err != nil || len(chats) != 2 {
		t.Fatal(chats, err)
	}
	chat := chats[0].ID
	_, turns := designDecisionChat(t, s, chat)
	original := turns[0].Model
	if original != chats[0].Model || !strings.Contains(original, `"model":"first"`) || strings.Contains(original, "fallback") {
		t.Fatal(chats, turns)
	}
	const model = `{"provider":"codex","model":"second","effort":"low","service_tier":"priority"}`
	checkDesignRoomWindow(t, dir, s, h, chat, model)
	designStatus(t, consolePost(h, "/design/send", fmt.Sprintf(`{"chat":%d,"text":"queue","mode":"queue","request_id":"queue"}`, chat)), 200, "")
	_, turns = designDecisionChat(t, s, chat)
	if turns[0].Model != original || !strings.Contains(turns[1].Model, `"model":"second"`) {
		t.Fatal(turns)
	}
	t.Run("invalid requests", func(t *testing.T) {
		checkDesignRoomModelRejections(t, h, chat, model)
	})
	t.Run("card answer", func(t *testing.T) {
		// A card answer snapshots the room, not the source question's earlier model.
		question, err := s.AcceptDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "ask", Model: original, AcceptsChoices: true}, c.now())
		designOK(t, err)
		card := json.RawMessage(`{"questions":[{"title":"choose","description":"question","options":[{"id":"a","label":"yes"},{"id":"b","label":"no"}],"recommended":"a"}]}`)
		designOK(t, s.AnswerDesignTurn(context.Background(), question.ID, 0, "question", store.DesignTurnMeta{Decision: card}, c.now()))
		designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, question.ChatID, model)), 200, "")
		for _, invalid := range []string{
			`{"chat":%d,"source_turn_id":%d,"answers":[{"option_id":"a"}],"request_id":"answer","text":"also"}`,
			`{"chat":%d,"source_turn_id":%d,"answers":[],"request_id":"answer"}`,
			`{"chat":%d,"source_turn_id":%d,"answers":[{"option_id":"a"},{"option_id":"a"}],"request_id":"answer"}`,
		} {
			designStatus(t, consolePost(h, "/design/choice/answer", fmt.Sprintf(invalid, question.ChatID, question.ID)), 400, "")
		}
		designStatus(t, consolePost(h, "/design/choice/answer", fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"answers":[{"option_id":"a"}],"request_id":"answer"}`, question.ChatID, question.ID)), 200, "")
		_, turns = designDecisionChat(t, s, question.ChatID)
		if turns[1].Kind != "answer" || !strings.Contains(turns[1].Model, `"model":"second"`) || turns[1].Text != "choose: yes" {
			t.Fatal(turns)
		}
	})
}

func checkDesignRoomWindow(t *testing.T, dir string, s *store.Store, h http.Handler, chat int64, model string) {
	// The stored capability window wins over the role entry's former 9999.
	withWindow := model[:len(model)-1] + `,"context_tokens":2345}`
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, withWindow)), 200, `"context_tokens":2345`)
	room := designRead(t, designFresh(dir, s), fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"].(map[string]any)
	if room["model"] != "second" || room["effort"] != "low" || room["service_tier"] != "priority" || room["context_tokens"] != float64(2345) {
		t.Fatal(room)
	}
	// Omitting the window stores the same capability window.
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model)), 200, `"context_tokens":2345`)
	room = designRead(t, designFresh(dir, s), fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"].(map[string]any)
	if room["context_tokens"] != float64(2345) {
		t.Fatal(room)
	}
}

func checkDesignRoomModelRejections(t *testing.T, h http.Handler, chat int64, model string) {
	body := fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model)
	for _, invalid := range []string{`{"chat":0,"model":` + model + `}`, fmt.Sprintf(`{"chat":%d,"model":null}`, chat), fmt.Sprintf(`{"chat":%d,"model":{"provider":"codex","model":"outside","effort":"high"}}`, chat), fmt.Sprintf(`{"chat":%d,"model":{"provider":"codex","model":"second","effort":"high"}}`, chat), fmt.Sprintf(`{"chat":%d,"model":%s,"extra":1}`, chat, model), fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model[:len(model)-1]+`,"context_tokens":9999}`), fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model[:len(model)-1]+`,"fallback":[{"provider":"codex","model":"other"}]}`)} {
		designStatus(t, consolePost(h, "/design/model", invalid), 400, "")
	}
	designStatus(t, consolePost(h, "/design/model", `{"chat":99999,"model":`+model+`}`), 404, "")
	for _, check := range []struct {
		body, origin string
		code         int
	}{{body, "http://foreign.invalid", 403}, {strings.Repeat(" ", 65537), "http://localhost:1234", 400}} {
		req := httptest.NewRequest("POST", "http://localhost:1234/design/model", strings.NewReader(check.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", check.origin)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		designStatus(t, out, check.code, "")
	}
}
