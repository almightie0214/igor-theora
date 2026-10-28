package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleDesignDefaultReads(t *testing.T) {
	testHome(t)
	for _, shown := range []bool{false, true} {
		t.Run(fmt.Sprint("shown=", shown), func(t *testing.T) {
			_, s, _, h := assistantConsole(t)
			path := settingsFileIn("theora.json")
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

const designRoomConfig = `{"assistant":{"mode":"sandbox","detect_threshold":0.8},"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":[{"provider":"codex","model":"first","effort":"high","context_tokens":9999},{"provider":"codex","model":"other","effort":"high","context_tokens":9999}]},"models":{"shown":["codex:first","codex:second"],"capabilities":{"codex:first":{"context_tokens":1234},"codex:second":{"context_tokens":2345,"reasoning_efforts":["low"],"service_tiers":[{"id":"priority","name":"Fast"}]}}}}`

const designSecondPick = `{"provider":"codex","model":"second","effort":"low","service_tier":"priority"}`
const designFirstPick = `{"provider":"codex","model":"first","effort":"high"}`

func TestConsoleDesignRoomModels(t *testing.T) {
	testHome(t)
	t.Run("last pick", checkDesignLastPick)
	t.Run("reviewer start", checkDesignReviewerStart)
	dir, s, c, h := assistantConsole(t)
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, designRoomConfig)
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
	t.Run("card answer", func(t *testing.T) {
		// A card answer snapshots the room, not the source question's model.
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

func checkDesignReviewerStart(t *testing.T) {
	testHome(t)
	for _, saved := range []string{"missing", "invalid"} {
		t.Run(saved, func(t *testing.T) {
			_, s, _, h := assistantConsole(t)
			shown := `[]`
			if saved == "invalid" {
				shown = `["codex:second"]`
				writeTestFile(t, settingsFileIn("design-model.json"), `{"provider":"codex","model":"outside","effort":"high"}`)
			}
			cfg := `{"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}},"models":{"shown":` + shown + `,"capabilities":{"codex:second":{"context_tokens":2345,"reasoning_efforts":["low"],"service_tiers":[{"id":"priority","name":"Fast"}]}}}}`
			writeTestFile(t, settingsPath(), cfg)
			initial := designRead(t, h, "/api/settings")["design_model"].(map[string]any)
			checkDesignReviewerLimits(t, h, initial)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Host = "localhost:1234"
				h.ServeHTTP(w, r)
			}))
			defer server.Close()
			browser := consoleModuleDir(t, "console_route_design_source_test.mjs", "console_dom_fixture.mjs", "rows_dom.mjs")
			runConsoleBrowser(t, browser, "console_route_design_source_test.mjs", server.URL, saved)
			chats, err := s.DesignChats(contractContext(t))
			designOK(t, err)
			if len(chats) != 1 {
				t.Fatal(chats)
			}
			room, turns := designDecisionChat(t, s, chats[0].ID)
			var model any
			designOK(t, json.Unmarshal([]byte(room.Model), &model))
			if len(turns) != 1 || turns[0].Model != room.Model || !reflect.DeepEqual(model, initial) {
				t.Fatal(room, turns, model, initial)
			}
			// Retro's start payload carries the target without a context window.
			delete(initial, "context_tokens")
			body, err := json.Marshal(map[string]any{"chat": 0, "text": "retro start", "model": initial})
			designOK(t, err)
			designStatus(t, consolePost(h, "/design/send", string(body)), 200, "")
			if saved == "missing" {
				if _, err := os.Stat(settingsFileIn("design-model.json")); !os.IsNotExist(err) {
					t.Fatal("start or send created a last pick", err)
				}
			} else {
				checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "second")
			}
		})
	}
}

func checkDesignReviewerLimits(t *testing.T, h http.Handler, initial map[string]any) {
	data, err := json.Marshal(initial)
	designOK(t, err)
	designStatus(t, consolePost(h, "/design/model", `{"chat":0,"model":`+string(data)+`}`), 400, "")
	for _, change := range []struct {
		key   string
		value any
	}{{"model", "grok-4.7"}, {"effort", "low"}, {"service_tier", "priority"}, {"context_tokens", 9999}} {
		var model map[string]any
		designOK(t, json.Unmarshal(data, &model))
		model[change.key] = change.value
		body, err := json.Marshal(map[string]any{"chat": 0, "text": "invalid snapshot", "model": model})
		designOK(t, err)
		designStatus(t, consolePost(h, "/design/send", string(body)), 400, "")
	}
}

func checkDesignLastPick(t *testing.T) {
	testHome(t)
	dir, s, c, h := assistantConsole(t)
	path := settingsPath()
	writeTestFile(t, path, designRoomConfig)
	ctx := context.Background()
	empty, err := s.AddDesignChat(ctx, "sandbox", nil, c.now())
	designOK(t, err)
	address := fmt.Sprintf("/api/design/%d", empty)
	file := settingsFileIn("design-model.json")
	checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "first")
	checkDesignPick(t, designRead(t, h, address)["chat"].(map[string]any)["model"], "first")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("reads created a last pick", err)
	}
	before, err := s.DesignChats(ctx)
	designOK(t, err)
	designStatus(t, consolePost(h, "/design/model", `{"chat":0,"model":`+designSecondPick+`}`), 200, `"context_tokens":2345`)
	after, err := s.DesignChats(ctx)
	designOK(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("new chat selection changed rooms", before, after)
	}
	data, err := os.ReadFile(file)
	designOK(t, err)
	var saved map[string]any
	designOK(t, json.Unmarshal(data, &saved))
	if !reflect.DeepEqual(saved, map[string]any{"provider": "codex", "model": "second", "effort": "low", "service_tier": "priority"}) {
		t.Fatal(saved)
	}
	checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "second")
	checkDesignPick(t, designRead(t, designFresh(dir, s), address)["chat"].(map[string]any)["model"], "second")
	telegram, err := s.AddDesignChat(ctx, "sandbox", nil, c.now())
	designOK(t, err)
	raw, code, err := c.designInputModel(ctx, nil, s, telegram)
	if err != nil || code != 200 {
		t.Fatal(raw, code, err)
	}
	var selected any
	designOK(t, json.Unmarshal([]byte(raw), &selected))
	checkDesignPick(t, selected, "second")
	chat := checkDesignPickSend(t, s, h, 0, "second")
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, designFirstPick)), 200, "")
	checkDesignPick(t, designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"], "first")
	checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "first")
	data, err = os.ReadFile(file)
	designOK(t, err)
	var first map[string]any
	designOK(t, json.Unmarshal(data, &first))
	if len(first) != 3 || first["service_tier"] != nil {
		t.Fatal("empty tier must be omitted", first)
	}
	designOK(t, s.SetDesignChatModel(ctx, empty, raw, c.now()))
	checkDesignPick(t, designRead(t, h, address)["chat"].(map[string]any)["model"], "second")
	checkDesignPickSend(t, s, h, empty, "second")
	t.Run("invalid requests", func(t *testing.T) {
		checkDesignRoomModelRejections(t, h, chat, designSecondPick)
	})
	unchanged, err := os.ReadFile(file)
	designOK(t, err)
	if string(unchanged) != string(data) {
		t.Fatal("reading, sending or rejected picks changed the last pick", string(unchanged))
	}
	checkDesignPickFallbacks(t, dir, s, h)
	checkDesignPickShared(t, dir, h)
	checkDesignPickWriteFailure(t, dir, s, h, chat)
}

func checkDesignPick(t *testing.T, value any, name string) {
	tokens, effort, tier := float64(1234), "high", any(nil)
	if name == "second" {
		tokens, effort, tier = 2345, "low", "priority"
	}
	model, ok := value.(map[string]any)
	if !ok || model["provider"] != "codex" || model["model"] != name || model["effort"] != effort || model["service_tier"] != tier || model["context_tokens"] != tokens || model["fallback"] != nil {
		t.Fatal("unexpected model", name, value)
	}
}

func checkDesignPickSend(t *testing.T, s *store.Store, h http.Handler, chat int64, name string) int64 {
	out := designPost(h, "/design/send", chat, 0, "message")
	designStatus(t, out, 200, "")
	var response map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
	checkDesignPick(t, response["input"].(map[string]any)["model"], name)
	id := int64(response["chat"].(float64))
	room, turns := designDecisionChat(t, s, id)
	if len(turns) != 1 || turns[0].Model != room.Model {
		t.Fatal(room, turns)
	}
	var model any
	designOK(t, json.Unmarshal([]byte(room.Model), &model))
	checkDesignPick(t, model, name)
	return id
}

func checkDesignPickFallbacks(t *testing.T, dir string, s *store.Store, h http.Handler) {
	file := settingsFileIn("design-model.json")
	designStatus(t, consolePost(h, "/design/model", `{"chat":0,"model":`+designSecondPick+`}`), 200, "")
	writeTestFile(t, settingsPath(), strings.Replace(designRoomConfig, `"codex:first","codex:second"`, `"codex:first"`, 1))
	checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "first")
	checkDesignPickSend(t, s, h, 0, "first")
	writeTestFile(t, settingsPath(), designRoomConfig)
	for _, invalid := range []string{
		`not JSON`,
		`{"provider":"codex","model":"second","effort":"high","service_tier":"priority"}`,
		`{"provider":"codex","model":"second","effort":"low","service_tier":"unknown"}`,
	} {
		writeTestFile(t, file, invalid)
		checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "first")
	}
}

func checkDesignPickShared(t *testing.T, dir string, h http.Handler) {
	other, _, _, otherHTTP := assistantConsole(t)
	data, err := json.Marshal(map[string]any{"project": map[string]any{"settings": settingsDir()}})
	designOK(t, err)
	writeTestFile(t, projectConfigPath(other), string(data))
	designStatus(t, consolePost(otherHTTP, "/design/model", `{"chat":0,"model":`+designSecondPick+`}`), 200, "")
	checkDesignPick(t, designRead(t, h, "/api/settings")["design_model"], "second")
	designStatus(t, consolePost(h, "/design/model", `{"chat":0,"model":`+designFirstPick+`}`), 200, "")
	checkDesignPick(t, designRead(t, otherHTTP, "/api/settings")["design_model"], "first")
	if _, err := os.Stat(filepath.Join(other, ".theora", "config", "design-model.json")); !os.IsNotExist(err) {
		t.Fatal("pick was written outside shared settings", err)
	}
}

func checkDesignPickWriteFailure(t *testing.T, dir string, s *store.Store, h http.Handler, chat int64) {
	file := settingsFileIn("design-model.json")
	designOK(t, os.Remove(file))
	designOK(t, os.Mkdir(file, 0700))
	before, err := s.DesignChats(context.Background())
	designOK(t, err)
	designStatus(t, consolePost(h, "/design/model", `{"chat":0,"model":`+designSecondPick+`}`), 500, "")
	after, err := s.DesignChats(context.Background())
	designOK(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed new pick changed rooms", before, after)
	}
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, designSecondPick)), 500, "")
	checkDesignPick(t, designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"], "second")
}

func checkDesignRoomWindow(t *testing.T, dir string, s *store.Store, h http.Handler, chat int64, model string) {
	// The stored capability window wins over the role entry's 9999.
	withWindow := model[:len(model)-1] + `,"context_tokens":2345}`
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, withWindow)), 200, `"context_tokens":2345`)
	room := designRead(t, designFresh(dir, s), fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"].(map[string]any)
	if room["model"] != "second" || room["effort"] != "low" || room["service_tier"] != "priority" || room["context_tokens"] != float64(2345) {
		t.Fatal(room)
	}
	designStatus(t, consolePost(h, "/design/model", fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model)), 200, `"context_tokens":2345`)
	room = designRead(t, designFresh(dir, s), fmt.Sprintf("/api/design/%d", chat))["chat"].(map[string]any)["model"].(map[string]any)
	if room["context_tokens"] != float64(2345) {
		t.Fatal(room)
	}
}

func checkDesignRoomModelRejections(t *testing.T, h http.Handler, chat int64, model string) {
	body := fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model)
	for _, invalid := range []string{`{"chat":-1,"model":` + model + `}`, `{"chat":0,"model":{"provider":"codex","model":"outside","effort":"high"}}`, fmt.Sprintf(`{"chat":%d,"model":null}`, chat), fmt.Sprintf(`{"chat":%d,"model":{"provider":"codex","model":"outside","effort":"high"}}`, chat), fmt.Sprintf(`{"chat":%d,"model":{"provider":"codex","model":"second","effort":"high"}}`, chat), fmt.Sprintf(`{"chat":%d,"model":%s,"extra":1}`, chat, model), fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model[:len(model)-1]+`,"context_tokens":9999}`), fmt.Sprintf(`{"chat":%d,"model":%s}`, chat, model[:len(model)-1]+`,"fallback":[{"provider":"codex","model":"other"}]}`)} {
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
