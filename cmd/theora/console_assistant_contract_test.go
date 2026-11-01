package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func caseConsolePartialRevision(t *testing.T) {
	for _, tc := range []struct {
		name, route string
		body        consoleRow
	}{
		{"limits", "/settings/limits", consoleRow{"max_parallel_tasks": 3, "compaction_percent": 80, "run_idle_timeout": "30m", "human_wait": "20m", "max_fix_rounds": 7}},
		{"cache", "/settings/cache", consoleRow{"chat_minutes": 12}},
		{"assistant", "/settings/assistant", consoleRow{"name": "new", "mode": "sandbox", "detect_threshold": 0.8}},
		{"rule add", "/settings/assistant/rule", consoleRow{"op": "add", "rule": config.AssistantRule{Kind: "send", Target: []string{"mail"}, Action: "ask"}}},
		{"rule delete", "/settings/assistant/rule", consoleRow{"op": "delete", "rule": config.DefaultAssistant().Rules[0]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			dir, _, c, h := writeConsole(t)
			writeTestFile(t, settingsPath(), "{}")
			settings, err := consoleSettings(dir)
			designOK(t, err)
			tc.body["revision"] = settings["revision"]
			wakes, published := 0, ""
			c.wakeEngine = func(string, string) {
				wakes++
				data, err := os.ReadFile(settingsPath())
				if err != nil {
					t.Error(err)
					return
				}
				published = fmt.Sprintf("%x", sha256.Sum256(data))
				if _, _, err := config.SaveJudgeCap(settingsPath(), 7, published); err != nil {
					t.Error(err)
				}
			}
			out := consolePost(h, tc.route, string(mustJSON(t, tc.body)))
			var response consoleRow
			designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
			if out.Code != 200 || wakes != 1 || published == "" || response["revision"] != published || response["previous_revision"] != settings["revision"] {
				t.Fatal("response must return its publication, not a later writer", out.Code, out.Body, published, wakes)
			}
			before := readFileString(t, settingsPath())
			if fmt.Sprintf("%x", sha256.Sum256([]byte(before))) == published {
				t.Fatal("intervening writer did not change revision")
			}
			tc.body["revision"] = published
			out = consolePost(h, tc.route, string(mustJSON(t, tc.body)))
			if out.Code != 409 || wakes != 1 || readFileString(t, settingsPath()) != before {
				t.Fatal("stale save changed file or woke engine", out.Code, out.Body, wakes)
			}
		})
	}
}

func caseConsoleAssistantAPI(t *testing.T) {
	testHome(t)
	t.Run("profile", checkAssistantNameNav)
	dir, s, _, h := assistantConsole(t)
	at := time.Now()
	chat, turn, run := assistantConsoleAsk(t, s, at)
	data := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	if data["chat"].(map[string]any)["id"] != float64(chat) {
		t.Fatal(data)
	}
	row := data["turns"].([]any)[0].(map[string]any)
	ask := row["asks"].([]any)[0].(map[string]any)
	if ask["status"] != "pending" || ask["run"] != float64(run) || ask["request"].(map[string]any)["cwd"] != "C:\\work" || len(row["blocked"].([]any)) != 1 {
		t.Fatal(row)
	}
	assistantFiles(t, dir, turn)
	if len(row["undo"].([]any)) != 0 {
		t.Fatal("active undo offered")
	}
	assistantFinished(t, s, turn, run)
	row = designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["turns"].([]any)[0].(map[string]any)
	if row["answer"] != "파일을 고쳤습니다\n\n"+store.DesignSteeredText || len(row["undo"].([]any)) != 2 || row["asks"].([]any)[0].(map[string]any)["status"] != "expired" {
		t.Fatal(row)
	}
	for _, path := range []string{"/assistant", "/api/assistant", "/settings/assistant"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
		code := 404
		if path == "/settings/assistant" {
			code = 405
		}
		designStatus(t, out, code, "")
	}
}

func caseConsoleAssistantDOM(t *testing.T) {
	testHome(t)
	dir, s, _, h := assistantConsole(t)
	writeTestFile(t, settingsFileIn("theora.json"), `{"assistant":{"mode":"sandbox","detect_threshold":0.8},"roles":{"reviewer":{"provider":"codex","model":"first","effort":"high"}},"models":{"shown":["codex:first","codex:second"],"capabilities":{"codex:first":{"context_tokens":1234},"codex:second":{"context_tokens":2345,"reasoning_efforts":["low","high"],"service_tiers":[{"id":"priority","name":"Fast"}]}}}}`)
	_, turn, run := assistantConsoleAsk(t, s, time.Now())
	assistantFinished(t, s, turn, run)
	assistantFiles(t, dir, turn)
	_, _, activeRun := assistantConsoleAsk(t, s, time.Now())
	assistantDisplayAsks(t, s, activeRun)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	defer server.Close()
	runConsoleBrowser(t, consoleReadRoot, "console_assistant_test.mjs", server.URL)
}

func caseConsoleAssistantDecide(t *testing.T) {
	testHome(t)
	for _, decision := range []string{"allow", "deny", "always", "telegram", "timeout", "closed", "run ended", "save error"} {
		t.Run(decision, func(t *testing.T) {
			_, s, c, h := assistantConsole(t)
			at := time.Now()
			if decision == "timeout" {
				at = at.Add(-11 * time.Minute)
			}
			chat, turn, run := assistantConsoleAsk(t, s, at)
			c.now = func() time.Time { return at.Add(time.Second) }
			path := settingsFileIn("theora.json")
			before := mcpBytes(t, path)
			choice, want := decision, 200
			switch decision {
			case "telegram":
				if _, err := s.DecideAssistantAsk(context.Background(), run, 1, "deny", "human", at); err != nil {
					t.Fatal(err)
				}
				choice, want = "always", 409
			case "timeout":
				c.now = time.Now
				choice = "allow"
				checkAssistantCardStatus(t, h, chat, "pending")
			case "closed":
				_, err := s.DecideAssistantAsk(context.Background(), run, 1, "closed", "engine", at)
				designOK(t, err)
				checkAssistantCardStatus(t, h, chat, "expired")
				choice, want = "always", 410
			case "run ended":
				assistantFinished(t, s, turn, run)
				choice, want = "always", 410
			case "save error":
				designOK(t, os.WriteFile(path, []byte(`{`), 0600))
				choice = "always"
			}
			body := fmt.Sprintf(`{"run":%d,"seq":1,"decision":%q}`, run, choice)
			out := consolePost(h, "/design/decide", body)
			designStatus(t, out, want, "")
			if decision == "save error" {
				designStatus(t, out, 200, "허용했지만 규칙 저장 실패")
				return
			}
			if decision == "always" {
				assistantSavedRule(t, path)
				saved := mcpBytes(t, path)
				designStatus(t, consolePost(h, "/design/decide", body), 409, "")
				if !bytes.Equal(saved, mcpBytes(t, path)) {
					t.Fatal("duplicate saved rule")
				}
			} else if !bytes.Equal(before, mcpBytes(t, path)) {
				t.Fatal("unexpected config write")
			}
			if want == 200 {
				got, err := s.AssistantDecision(context.Background(), run, 1)
				if err != nil || got != choice {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func checkAssistantCardStatus(t *testing.T, h http.Handler, chat int64, status string) {
	row := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["turns"].([]any)[0].(map[string]any)
	if row["asks"].([]any)[0].(map[string]any)["status"] != status {
		t.Fatal(row)
	}
}

func caseConsoleAssistantUndo(t *testing.T) {
	testHome(t)
	t.Run("stop cleanup", checkAssistantUndoStopping)
	dir, s, _, h := assistantConsole(t)
	_, turn, run := assistantConsoleAsk(t, s, time.Now())
	files := assistantFiles(t, dir, turn)
	body := fmt.Sprintf(`{"turn":%d}`, turn)
	designStatus(t, consolePost(h, "/design/undo", body), 404, "")
	assistantFinished(t, s, turn, run)
	out := consolePost(h, "/design/undo", body)
	designStatus(t, out, 200, "")
	var result struct{ Restored, Skipped []string }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &result))
	if len(result.Restored) != 1 || result.Restored[0] != files[0] || len(result.Skipped) != 1 || result.Skipped[0] != files[1] {
		t.Fatal(result)
	}
	if string(mcpBytes(t, files[0])) != "before" || string(mcpBytes(t, files[1])) != "later" {
		t.Fatal("undo changed later content")
	}
	designStatus(t, consolePost(h, "/design/undo", body), 404, "")
}

func assistantConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s, c, h := writeConsole(t)
	designOK(t, config.SaveAssistantSettings(settingsFileIn("theora.json"), "", "sandbox", nil, 0.8, nil, nil))
	return dir, s, c, h
}

func assistantConsoleAsk(t *testing.T, s *store.Store, at time.Time) (int64, int64, int64) {
	ctx := context.Background()
	chats, err := s.DesignChats(ctx)
	designOK(t, err)
	var chat int64
	if len(chats) == 0 {
		chat, err = s.AddDesignChat(ctx, "sandbox", nil, at)
		designOK(t, err)
	} else {
		chat = chats[0].ID
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "파일을 고쳐 줘"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	if _, err := s.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, run, at); err != nil {
		t.Fatal(err)
	}
	ask := store.AssistantAsk{Seq: 1, At: at, Kind: "run", Argv: []string{"echo", "<img src=x onerror=alert(1)>  two\nlines"}, Cwd: "C:\\work", Outside: true, Reason: "외부 내용\n  확인", Rule: &store.AssistantRule{Kind: "run", Target: []string{"echo"}, Outside: true, Action: "allow"}}
	assistantNote(t, s, run, map[string]any{"assistant_ask": ask}, at)
	assistantNote(t, s, run, map[string]any{"assistant_blocked": map[string]any{"source": "<img src=x>", "text": "<script>blocked()</script>\n  original"}}, at)
	return chat, turn.ID, run
}

func assistantDisplayAsks(t *testing.T, s *store.Store, run int64) {
	at := time.Now()
	asks := []store.AssistantAsk{
		{Seq: 2, At: at, Kind: "send", Tool: "mail.send", Input: `{"body":"<img src=x>","token":"[redacted]"}`, Reason: "메일 보내기", Rule: &store.AssistantRule{Kind: "send", Target: []string{"mail.send"}, Action: "allow"}},
		{Seq: 3, At: at, Kind: "write", Tool: "edit_file", Exists: true, Path: "C:\\notes\\<draft>.txt", Bytes: 42, Old: "<script>old</script>\n  old", New: "<img src=x>\n  new", Reason: "폴더 밖 파일"},
		{Seq: 4, At: at.Add(-11 * time.Minute), Kind: "run", Argv: []string{"old-open"}},
		{Seq: 5, At: at, Kind: "write", Tool: "write_file", Path: "C:\\new.txt", Bytes: 14, Preview: "<b>preview</b>"},
		{Seq: 6, At: at, Kind: "write", Tool: "delete_file", Exists: true, Path: "C:\\delete.txt", Bytes: 20},
		{Seq: 7, At: at, Kind: "write", Tool: "write_file", Exists: true, Path: "C:\\existing.txt", Bytes: 14, Preview: "<b>replace</b>"},
		{Seq: 8, At: at, Kind: "write", Tool: "edit_file", Exists: true, Path: "C:\\delete-lines.txt", Bytes: 0, Old: "<b>delete</b>\n  line\n", New: ""},
	}
	for _, ask := range asks {
		assistantNote(t, s, run, map[string]any{"assistant_ask": ask}, at)
	}
}

func assistantFiles(t *testing.T, dir string, turn int64) []string {
	root, err := filepath.EvalSymlinks(dir)
	designOK(t, err)
	files := []string{filepath.Join(root, "restored.txt"), filepath.Join(root, "changed.txt")}
	undo := filepath.Join(dir, ".theora", "assistant", "undo", strconv.FormatInt(turn, 10))
	designOK(t, os.MkdirAll(undo, 0700))
	sum := sha256.Sum256([]byte("after"))
	entries := []map[string]any{}
	for i, path := range files {
		name := strconv.Itoa(i)
		designOK(t, os.WriteFile(path, []byte("after"), 0600))
		designOK(t, os.WriteFile(filepath.Join(undo, name), []byte("before"), 0600))
		entries = append(entries, map[string]any{"path": path, "root": root, "existed": true, "file": name, "after": hex.EncodeToString(sum[:])})
	}
	designOK(t, os.WriteFile(files[1], []byte("later"), 0600))
	raw, err := json.Marshal(entries)
	designOK(t, err)
	designOK(t, os.WriteFile(filepath.Join(undo, "index.json"), raw, 0600))
	return files
}

func assistantFinished(t *testing.T, s *store.Store, turn, run int64) {
	ctx := context.Background()
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", "", store.Usage{}, time.Now()))
	designOK(t, s.AnswerDesignTurn(ctx, turn, run, "파일을 고쳤습니다", store.DesignTurnMeta{Notice: store.DesignSteeredText}, time.Now()))
}

func assistantNote(t *testing.T, s *store.Store, run int64, note any, at time.Time) {
	raw, err := json.Marshal(note)
	designOK(t, err)
	designOK(t, s.AppendEvent(context.Background(), run, "note", string(raw), at))
}

func assistantSavedRule(t *testing.T, path string) {
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	designOK(t, err)
	count := 0
	for _, r := range cfg.Assistant.Rules {
		if len(r.Target) > 0 && r.Target[0] == "echo" {
			count++
		}
	}
	if count != 1 {
		t.Fatal(cfg.Assistant.Rules)
	}
}

func checkAssistantUndoStopping(t *testing.T) {
	testHome(t)
	dir, s, c, h := assistantConsole(t)
	c.wakeEngine = func(string, string) {}
	chat, turn, run := assistantConsoleAsk(t, s, time.Now())
	assistantFiles(t, dir, turn)
	body := fmt.Sprintf("{\"turn\":%d}", turn)
	designStatus(t, consolePost(h, "/design/stop", fmt.Sprintf("{\"chat\":%d,\"turn\":%d}", chat, turn)), 200, "")
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	row := detail["turns"].([]any)[0].(map[string]any)
	if len(row["undo"].([]any)) != 0 {
		t.Fatal("undo offered during stop cleanup", row)
	}
	designStatus(t, consolePost(h, "/design/undo", body), 409, "")
	designOK(t, s.FinishRun(context.Background(), run, "failed", "interrupted", "", store.Usage{}, time.Now()))
	designStatus(t, consolePost(h, "/design/undo", body), 200, "")
}
