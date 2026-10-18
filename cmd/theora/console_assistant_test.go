package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func assistantConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s, c, h := writeConsole(t)
	if err := config.SaveAssistantSettings(filepath.Join(dir, ".theora", "config", "theora.json"), true, "sandbox", nil, 0.8, nil); err != nil {
		t.Fatal(err)
	}
	return dir, s, c, h
}

func assistantConsoleAsk(t *testing.T, s *store.Store, at time.Time) (int64, int64, int64) {
	ctx := context.Background()
	chat, err := s.AssistantChat(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "파일을 고쳐 줘"}, at)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, run, at); err != nil {
		t.Fatal(err)
	}
	ask := store.AssistantAsk{Seq: 1, At: at, Kind: "run", Argv: []string{"echo", "<img src=x onerror=alert(1)>  two\nlines"}, Cwd: "C:\\work", Outside: true, Reason: "외부 내용\n  확인", Rule: &store.AssistantRule{Kind: "run", Target: []string{"echo"}, Outside: true, Action: "allow"}}
	assistantNote(t, s, run, map[string]any{"assistant_ask": ask}, at)
	assistantNote(t, s, run, map[string]any{"assistant_blocked": map[string]any{"source": "<img src=x>", "text": "<script>blocked()</script>\n  original"}}, at)
	return chat, turn.ID, run
}

func assistantNote(t *testing.T, s *store.Store, run int64, note any, at time.Time) {
	raw, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), run, "note", string(raw), at); err != nil {
		t.Fatal(err)
	}
}

func assistantFiles(t *testing.T, dir string, turn int64) []string {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{filepath.Join(root, "restored.txt"), filepath.Join(root, "changed.txt")}
	undo := filepath.Join(dir, ".theora", "assistant", "undo", strconv.FormatInt(turn, 10))
	if err := os.MkdirAll(undo, 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("after"))
	entries := []map[string]any{}
	for i, path := range files {
		name := strconv.Itoa(i)
		if err := os.WriteFile(path, []byte("after"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(undo, name), []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, map[string]any{"path": path, "root": root, "existed": true, "file": name, "after": hex.EncodeToString(sum[:])})
	}
	if err := os.WriteFile(files[1], []byte("later"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(undo, "index.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return files
}

func assistantFinished(t *testing.T, s *store.Store, turn, run int64) {
	ctx := context.Background()
	if err := s.FinishRun(ctx, run, "succeeded", "", "", store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerDesignTurn(ctx, turn, run, "파일을 고쳤습니다", store.DesignTurnMeta{}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleAssistantAPI(t *testing.T) {
	dir, s, _, h := assistantConsole(t)
	initial := designRead(t, h, "/api/assistant")
	at := time.Now()
	chat, turn, run := assistantConsoleAsk(t, s, at)
	data := designRead(t, h, "/api/assistant")
	if initial["chat"].(map[string]any)["id"] != float64(chat) {
		t.Fatal("assistant chat changed")
	}
	if data["chat"].(map[string]any)["id"] != float64(chat) {
		t.Fatal(data)
	}
	row := data["turns"].([]any)[0].(map[string]any)
	ask := row["asks"].([]any)[0].(map[string]any)
	if ask["status"] != "pending" || ask["run"] != float64(run) || ask["request"].(map[string]any)["cwd"] != "C:\\work" || len(row["blocked"].([]any)) != 1 {
		t.Fatal(row)
	}
	assistantFiles(t, dir, turn)
	if _, ok := row["undo"]; ok {
		t.Fatal("active undo offered")
	}
	assistantFinished(t, s, turn, run)
	row = designRead(t, h, "/api/assistant")["turns"].([]any)[0].(map[string]any)
	if len(row["undo"].([]any)) != 2 || row["asks"].([]any)[0].(map[string]any)["status"] != "expired" {
		t.Fatal(row)
	}
	for _, path := range []string{"/assistant", "/design"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
		if out.Code != 200 || !strings.Contains(out.Body.String(), `href="/assistant" data-assistant>`) {
			t.Fatal(out.Code, "missing enabled nav")
		}
	}
	if err := config.SaveAssistantSettings(filepath.Join(dir, ".theora", "config", "theora.json"), false, "", nil, 0, nil); err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/assistant", nil))
	designStatus(t, out, 409, "콘솔 설정에서 비서를 켜세요")
	out = httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/assistant", nil))
	if strings.Contains(out.Body.String(), `href="/assistant"`) {
		t.Fatal("disabled nav remains in document")
	}
}

func TestConsoleAssistantDecide(t *testing.T) {
	for _, decision := range []string{"allow", "deny", "always", "telegram", "expired", "closed", "save error"} {
		t.Run(decision, func(t *testing.T) {
			dir, s, c, h := assistantConsole(t)
			at := time.Now()
			_, turn, run := assistantConsoleAsk(t, s, at)
			c.now = func() time.Time { return at.Add(time.Second) }
			path := filepath.Join(dir, ".theora", "config", "theora.json")
			before := mcpBytes(t, path)
			choice, want := decision, 200
			switch decision {
			case "telegram":
				if _, err := s.DecideAssistantAsk(context.Background(), run, 1, "deny", "human", at); err != nil {
					t.Fatal(err)
				}
				choice, want = "always", 409
			case "expired":
				c.now = func() time.Time { return at.Add(10 * time.Minute) }
				choice, want = "always", 410
			case "closed":
				assistantFinished(t, s, turn, run)
				choice, want = "always", 410
			case "save error":
				if err := config.SaveAssistantSettings(path, false, "", nil, 0, nil); err != nil {
					t.Fatal(err)
				}
				choice = "always"
			}
			body := fmt.Sprintf(`{"run":%d,"seq":1,"decision":%q}`, run, choice)
			out := consolePost(h, "/assistant/decide", body)
			designStatus(t, out, want, "")
			if decision == "save error" {
				designStatus(t, out, 200, "허용했지만 규칙 저장 실패")
				return
			}
			if decision == "always" {
				assistantSavedRule(t, path)
				saved := mcpBytes(t, path)
				designStatus(t, consolePost(h, "/assistant/decide", body), 409, "")
				if !bytes.Equal(saved, mcpBytes(t, path)) {
					t.Fatal("duplicate saved rule")
				}
			} else if !bytes.Equal(before, mcpBytes(t, path)) {
				t.Fatal("unexpected config write")
			}
			if want == 200 {
				got, err := s.AssistantDecision(context.Background(), run, 1)
				if err != nil || got != decision {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func assistantSavedRule(t *testing.T, path string) {
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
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

func TestConsoleAssistantInvalid(t *testing.T) {
	dir, s, _, h := assistantConsole(t)
	_, _, run := assistantConsoleAsk(t, s, time.Now())
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before := mcpBytes(t, path)
	for _, route := range []string{"/assistant/decide", "/assistant/undo"} {
		for _, body := range []string{`{}`, `{"turn":-1}`, `{"run":1,"seq":1,"decision":"other"}`, `{"extra":true}`} {
			designStatus(t, consolePost(h, route, body), 400, "")
		}
		req := httptest.NewRequest("POST", "http://localhost:1234"+route, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		designStatus(t, out, 403, "")
		req = httptest.NewRequest("POST", "http://localhost:1234"+route, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "text/plain")
		out = httptest.NewRecorder()
		h.ServeHTTP(out, req)
		designStatus(t, out, 400, "")
	}
	if !bytes.Equal(before, mcpBytes(t, path)) {
		t.Fatal("invalid changed config")
	}
	if got, err := s.AssistantDecision(context.Background(), run, 1); err != nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestConsoleAssistantSend(t *testing.T) {
	_, s, _, h := assistantConsole(t)
	chat, err := s.AssistantChat(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"chat":%d,"text":"등록","mode":"send","accepts_choices":false}`, chat)
	out := consolePost(h, "/design/send", body)
	designStatus(t, out, 200, "")
	data := designRead(t, h, "/api/assistant")
	if data["chat"].(map[string]any)["id"] != float64(chat) || len(data["turns"].([]any)) != 1 {
		t.Fatal(data)
	}
}

func TestConsoleAssistantUndo(t *testing.T) {
	dir, s, _, h := assistantConsole(t)
	_, turn, run := assistantConsoleAsk(t, s, time.Now())
	files := assistantFiles(t, dir, turn)
	body := fmt.Sprintf(`{"turn":%d}`, turn)
	designStatus(t, consolePost(h, "/assistant/undo", body), 404, "")
	assistantFinished(t, s, turn, run)
	out := consolePost(h, "/assistant/undo", body)
	designStatus(t, out, 200, "")
	var result struct{ Restored, Skipped []string }
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Restored) != 1 || result.Restored[0] != files[0] || len(result.Skipped) != 1 || result.Skipped[0] != files[1] {
		t.Fatal(result)
	}
	if string(mcpBytes(t, files[0])) != "before" || string(mcpBytes(t, files[1])) != "later" {
		t.Fatal("undo changed later content")
	}
	designStatus(t, consolePost(h, "/assistant/undo", body), 404, "")
}

func assistantDisplayAsks(t *testing.T, s *store.Store, run int64) {
	at := time.Now()
	asks := []store.AssistantAsk{
		{Seq: 2, At: at, Kind: "send", Tool: "mail.send", Input: `{"body":"<img src=x>","token":"[redacted]"}`, Reason: "메일 보내기", Rule: &store.AssistantRule{Kind: "send", Target: []string{"mail.send"}, Action: "allow"}},
		{Seq: 3, At: at, Kind: "write", Tool: "edit_file", Exists: true, Path: "C:\\notes\\<draft>.txt", Bytes: 42, Old: "<script>old</script>\n  old", New: "<img src=x>\n  new", Reason: "폴더 밖 파일"},
		{Seq: 4, At: at.Add(-11 * time.Minute), Kind: "run", Argv: []string{"expired"}},
		{Seq: 5, At: at, Kind: "write", Tool: "write_file", Path: "C:\\new.txt", Bytes: 14, Preview: "<b>preview</b>"},
		{Seq: 6, At: at, Kind: "write", Tool: "delete_file", Exists: true, Path: "C:\\delete.txt", Bytes: 20},
		{Seq: 7, At: at, Kind: "write", Tool: "write_file", Exists: true, Path: "C:\\existing.txt", Bytes: 14, Preview: "<b>replace</b>"},
		{Seq: 8, At: at, Kind: "write", Tool: "edit_file", Exists: true, Path: "C:\\delete-lines.txt", Bytes: 0, Old: "<b>delete</b>\n  line\n", New: ""},
	}
	for _, ask := range asks {
		assistantNote(t, s, run, map[string]any{"assistant_ask": ask}, at)
	}
}

func TestConsoleAssistantDOM(t *testing.T) {
	dir, s, _, h := assistantConsole(t)
	_, turn, run := assistantConsoleAsk(t, s, time.Now())
	assistantFinished(t, s, turn, run)
	assistantFiles(t, dir, turn)
	_, _, activeRun := assistantConsoleAsk(t, s, time.Now())
	assistantDisplayAsks(t, s, activeRun)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	defer server.Close()
	cmd := exec.Command("node", "console_assistant_test.mjs", server.URL)
	cmd.Dir = consoleModuleDir(t, "console_assistant_test.mjs", "console_project_route_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
