package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleStandard(t *testing.T) {
	home := projectHome(t)
	dir, s, chat := standardFixture(t)
	extra := filepath.Join(t.TempDir(), "🧪 프로젝트")
	if err := os.MkdirAll(extra, 0700); err != nil {
		t.Fatal(err)
	}
	configProject(t, extra)
	consoleSourceFixture(t, extra, "다른 프로젝트의 Goal")
	projectionSQL(t, extra, "INSERT INTO run_control(id,mode,target,execution_contract,auto_start) VALUES(1,'stopped','',1,0) ON CONFLICT(id) DO UPDATE SET execution_contract=1,auto_start=0")
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: extra, Branch: "main"}})
	script, err := os.ReadFile(filepath.Join(consoleModuleDir(t, "console_standard_check.js"), "console_standard_check.js"))
	if err != nil {
		t.Fatal(err)
	}
	reports := make(chan string, 1)
	server := httptest.NewUnstartedServer(nil)
	app := uiHandler(s, dir, server.Listener.Addr().String(), "127.0.0.1:1")
	server.Config.Handler = standardHandler(app, script, chat, reports, s, dir)
	server.Start()
	defer server.Close()
	browser := shellBrowser(t)
	t.Logf("Browser: %s; temporary HOME/store/profile; ephemeral HTTP %s; shipped console assets", browser, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, size := range [][2]int{{1440, 900}, {1024, 768}, {390, 844}} {
		runStandardBrowser(t, ctx, browser, server.URL, size, reports)
	}
}

func standardFixture(t *testing.T) (string, *store.Store, int64) {
	dir, s, db := consoleCompareFixture(t, "standard")
	standardRoleConfig(t, dir)
	compareSQL(t, db, "UPDATE tasks SET title='🧪 비교 원본' WHERE goal_id='source' AND id='one'")
	addSeqGoal(t, s, `{"id":"ui","title":"🧪 표준 Goal","spec":"# 설명\n\n> 중립 인용\n\n**굵은 글자**와 본문","tasks":[{"id":"pending","title":"🧪 Task 대기","spec":"s","touches":["a"]},{"id":"ready","title":"준비","spec":"s","touches":["b"]},{"id":"running","title":"실행 중","spec":"s","touches":["c"]},{"id":"blocked","title":"막힘","spec":"s","touches":["d"]},{"id":"done","title":"완료","spec":"s","touches":["e"]},{"id":"paused","title":"일시정지","spec":"s","touches":["f"]},{"id":"budget","title":"예산 대기","spec":"s","touches":["h"]}]}`)
	for _, status := range []string{"pending", "ready", "running", "blocked", "done", "paused"} {
		compareSQL(t, db, "UPDATE tasks SET status=?,attempt=1 WHERE goal_id='ui' AND id=?", status, status)
	}
	compareSQL(t, db, "UPDATE tasks SET brief=? WHERE goal_id='ui' AND id='running'", `{"why":"이 설명은 상세 패널 폭보다 긴 문장입니다. 줄바꿈이 없으면 한 줄로 표를 가로로 늘립니다. 같은 문장을 이어 상세에서 여러 줄로 읽혀야 합니다. 이 설명은 상세 패널 폭보다 긴 문장입니다. 줄바꿈이 없으면 한 줄로 표를 가로로 늘립니다.","what":"실행 중 작업의 전체 설명","how":"상세 개요에서 문장 줄바꿈을 유지합니다"}`)
	compareSQL(t, db, "UPDATE tasks SET blocked_reason='needs_input: 질문' WHERE goal_id='ui' AND id='blocked'")
	compareSQL(t, db, "UPDATE tasks SET status='blocked',blocked_reason='budget_exhausted: 승인 필요' WHERE goal_id='ui' AND id='budget'")
	addSeqGoal(t, s, `{"id":"closed","title":"닫힌 Goal","spec":"s","tasks":[{"id":"done","title":"닫힌 작업","spec":"s","touches":["g"]}]}`)
	compareSQL(t, db, "UPDATE tasks SET status='done' WHERE goal_id='closed'")
	if _, err := s.CloseGoal(context.Background(), "closed", "표준 fixture", "human"); err != nil {
		t.Fatal(err)
	}
	addSeqGoal(t, s, `{"id":"graph","title":"그래프 표준","spec":"s","tasks":[{"id":"a","title":"첫 완료","spec":"s","touches":["graph-a"]},{"id":"b","title":"두 줄로 읽을 수 있는 긴 그래프 제목입니다. 나머지 전체 제목은 툴팁과 상세에서 읽습니다.","spec":"s","touches":["graph-b"],"deps":["a"]},{"id":"c","title":"다음 작업","spec":"s","touches":["graph-c"],"deps":["b","ui/done"]},{"id":"leaf","title":"마지막 작업","spec":"s","touches":["graph-leaf"],"deps":["c"]}]}`)
	compareSQL(t, db, "UPDATE tasks SET status='done' WHERE goal_id='graph' AND id IN ('a','b')")
	at := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	standardRuns(t, s, at)
	consoleAccountFile(t, dir, "codex", "codex", "standard@example.invalid", "test-account")
	if err := s.SaveQuota(context.Background(), "codex", store.Quota{Plan: "pro", Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: 42}}}, at); err != nil {
		t.Fatal(err)
	}
	ref, _ := telegramAsked(t, s)
	newRunRequest(t, s, ref, []string{"curl", strings.Repeat("long-argument-", 40)}, "명령 승인을 확인하세요")
	chat, turn, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: strings.Repeat("사용자 메시지와 긴 설명을 끝까지 줄바꿈하여 읽습니다. ", 40)}, at)
	if err != nil {
		t.Fatal(err)
	}
	designAnswered(t, s, turn, false)
	return dir, s, chat
}

func standardRoleConfig(t *testing.T, dir string) {
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]json.RawMessage
	var roles map[string]json.RawMessage
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(cfg["roles"], &roles); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"maestro", "briefer", "designer"} {
		delete(roles, name)
	}
	cfg["roles"], err = json.Marshal(roles)
	if err != nil {
		t.Fatal(err)
	}
	body, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(body))
}

func standardRuns(t *testing.T, s *store.Store, at time.Time) {
	for round := 1; round <= 2; round++ {
		id, err := s.StartRun(context.Background(), store.Run{GoalID: "ui", TaskID: "running", Stage: "implement", Attempt: 1, Round: round, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range [][2]string{
			{"tool_call", `{"name":"read_file","arguments":{"path":"a.go"}}`},
			{"tool_call", `{"name":"edit_file","arguments":{"path":"a.go","old":"old","new":"new"}}`},
			{"tool_call", `{"name":"run","arguments":{"argv":["go","test"]}}`},
			{"tool_result", `{"exit_code":1,"stderr":"example failure"}`},
			{"tool_call", `{"name":"submit","arguments":{"summary":"제출 요약","tests_run":["go test"]}}`},
			{"note", `{"지적":"지적 내용"}`},
		} {
			if err := s.AppendEvent(context.Background(), id, event[0], event[1], at); err != nil {
				t.Fatal(err)
			}
		}
		if round == 2 {
			for _, event := range [][2]string{
				{"tool_result", `{"Argv":["go","test"],"ExitCode":0}`},
				{"tool_result", `{"Argv":["go","test","./cmd/theora"],"ExitCode":1,"Duration":12000000000}`},
			} {
				if err := s.AppendEvent(context.Background(), id, event[0], event[1], at); err != nil {
					t.Fatal(err)
				}
			}
		}
		if round == 1 {
			if err := s.FinishRun(context.Background(), id, "succeeded", "", "", store.Usage{}, at); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func standardHandler(app http.Handler, script []byte, chat int64, reports chan<- string, s *store.Store, dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/snapshot", "/api/quotas":
			kind := strings.TrimPrefix(r.URL.Path, "/api/")
			if r.Header.Get("X-Standard-Fail") == kind {
				http.Error(w, "standard "+kind+" unavailable", http.StatusServiceUnavailable)
				return
			}
			app.ServeHTTP(w, r)
		case "/tasks":
			standardTasks(w, r, app)
		case "/standard-host":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<iframe title="Console standard viewport" width="%s" height="%s" data-chat="%d"></iframe><script type="module" src="/standard-check.js"></script>`, r.URL.Query().Get("width"), r.URL.Query().Get("height"), chat)
		case "/touch-tasks":
			// Exercise the shipped DOM/controller with deterministic coarse media.
			// This is not the operator's physical-touch overlap observation.
			body, err := consoleFiles.ReadFile("console/index.html")
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			body = bytes.ReplaceAll(body, []byte("/static/console.css"), []byte("/touch-console.css"))
			patch := `<script>const media=window.matchMedia.bind(window);window.matchMedia=q=>q.includes('hover: none')||q.includes('pointer: coarse')?{matches:true,addEventListener(){}}:media(q);</script>`
			body = bytes.Replace(body, []byte(`<script type="module"`), []byte(patch+`<script type="module"`), 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(body)
		case "/touch-console.css":
			body, err := consoleFiles.ReadFile("console/console.css")
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Write(bytes.ReplaceAll(body, []byte("@media (hover: none),(pointer: coarse)"), []byte("@media all")))
		case "/standard-settings-file":
			body, err := os.ReadFile(filepath.Join(dir, ".theora", "config", "theora.json"))
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(body)
		case "/standard-check.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Write(script)
		case "/standard-log-event":
			standardWriteLog(w, r, s)
		case "/standard-result":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			reports <- string(body)
			w.WriteHeader(http.StatusNoContent)
		default:
			app.ServeHTTP(w, r)
		}
	})
}

func standardTasks(w http.ResponseWriter, r *http.Request, app http.Handler) {
	if r.URL.Query().Get("standard-load") != "1" {
		app.ServeHTTP(w, r)
		return
	}
	body, err := consoleFiles.ReadFile("console/index.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	patch := `<script>const initialFetch=window.fetch.bind(window);window.fetch=async(...args)=>{if(args[0]==='/api/snapshot'&&!window.releaseSnapshot)await new Promise(resolve=>window.releaseSnapshot=resolve);return initialFetch(...args);};</script>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(bytes.Replace(body, []byte(`<script type="module"`), []byte(patch+`<script type="module"`), 1))
}

func standardWriteLog(w http.ResponseWriter, r *http.Request, s *store.Store) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	if err := standardLogEvent(s); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func standardLogEvent(s *store.Store) error {
	runs, err := s.Runs(context.Background(), graph.TaskRef{GoalID: "ui", ID: "running"}, nil)
	if err != nil {
		return err
	}
	var id int64
	for _, run := range runs {
		if run.Status == "running" {
			id = run.ID
		}
	}
	if id == 0 {
		return fmt.Errorf("open run missing")
	}
	return s.AppendEvent(context.Background(), id, "note", `{"text":"standard new log"}`, time.Now())
}

func runStandardBrowser(t *testing.T, ctx context.Context, browser, origin string, size [2]int, reports <-chan string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--no-sandbox", "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-sync", "--force-device-scale-factor=1", "--window-size=1600,1100", "--user-data-dir="+t.TempDir(), fmt.Sprintf("%s/standard-host?width=%d&height=%d", origin, size[0], size[1]))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var raw string
	select {
	case raw = <-reports:
	case <-ctx.Done():
	}
	cancel()
	err := cmd.Wait()
	if raw == "" {
		t.Fatalf("no standard report: %v\n%s", err, output.String())
	}
	t.Logf("Actual standard report: %s (browser terminated after report: %v)", raw, err)
	var report struct {
		Status  string `json:"status"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
		Screens int    `json:"screens"`
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil || report.Status != "pass" || report.Width != size[0] || report.Height != size[1] || report.Screens != 84 {
		t.Fatalf("standard check failed: %v %s", err, raw)
	}
}
