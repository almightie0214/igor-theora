package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTelegramApprovesRun(t *testing.T) {
	for _, scenario := range []string{"승인", "거부", "other", "space", "long", "missing", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ref, _ := telegramAsked(t, s)
			reason := "check host"
			if scenario == "long" {
				reason = strings.Repeat("x", 4001)
			}
			request := newRunRequest(t, s, ref, []string{"go", "env", "GOOS"}, reason)
			original := sentRunRequest(t, b, s, api)
			text, want := scenario, "명령 "+scenario+"을 기록했습니다"
			switch scenario {
			case "other":
				text, want = "/status", "승인 또는 거부로 답장하세요"
			case "space":
				text, want = "승인 ", "승인 또는 거부로 답장하세요"
			case "long", "missing":
				text, want = "승인", "argv가 길어 콘솔에서 승인하세요"
				if scenario == "missing" {
					original.Text = ""
				}
			case "expired":
				text, want = "승인", "만료됨"
				if err := s.Retry(b.ctx, ref, "human"); err != nil {
					t.Fatal(err)
				}
			}
			u := telegramUpdate{Message: &telegramMessage{ID: 100, Chat: telegramChat{ID: 42, Type: "private"}, Text: text, Reply: original}}
			b.accept(b.ctx, s, b.session, u)
			if got := api.sends[len(api.sends)-1]["text"]; got != want {
				t.Fatal(got, want)
			}
			checkTelegramRunDecision(t, s, request, scenario)
			if scenario == "승인" || scenario == "거부" {
				b.accept(b.ctx, s, b.session, u)
				if got := api.sends[len(api.sends)-1]["text"]; got != "이미 처리됨" {
					t.Fatal(got)
				}
			}
		})
	}
}

func sentRunRequest(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture) *telegramMessage {
	if err := b.notify(b.ctx, s); err != nil {
		t.Fatal(err)
	}
	for i, sent := range api.sends {
		if text := sent["text"].(string); strings.HasPrefix(text, "🔧") {
			return &telegramMessage{ID: int64(i + 1), Text: text}
		}
	}
	t.Fatal("no command request", api.sends)
	return nil
}

func checkTelegramRunDecision(t *testing.T, s *store.Store, request store.RunRequest, scenario string) {
	requests, err := s.RunRequests(context.Background(), request.Task)
	if err != nil || len(requests) != 1 {
		t.Fatal(requests, err)
	}
	decided := scenario == "승인" || scenario == "거부"
	if (requests[0].Approval != nil) != decided {
		t.Fatal(requests)
	}
	if decided {
		if *requests[0].Approval != (scenario == "승인") {
			t.Fatal(requests)
		}
	}
	runs, err := s.Runs(context.Background(), request.Task, nil)
	if err != nil || len(runs) != 2 {
		t.Fatal(runs, err)
	}
	for _, run := range runs {
		events, err := s.Events(context.Background(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if strings.Contains(event.Payload, "operator_answer") {
				t.Fatal("command reply became an answer", event)
			}
		}
	}
	if yes, err := s.HasBriefing(context.Background(), 42, 100); err != nil || yes {
		t.Fatal("command reply became a briefing", yes, err)
	}
}

func TestExecutionTelegram(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	ctx := context.Background()
	replies := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		replies <- body.Text
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer server.Close()
	bot := newTelegram(ctx, a, "", server.URL, newConsoleSignals())
	bot.cfg.Token, bot.cfg.ChatID = "test", 42
	send := func(chat int64, text string) {
		bot.accept(ctx, sa, bot.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: chat}, Text: text}})
	}
	send(99, "/run")
	selectedConsoleExecution(t, sa)
	if len(replies) != 0 {
		t.Fatal("unauthorized chat received a reply")
	}
	send(42, "/run")
	awaitSignal(t, wake)
	selectedConsoleExecution(t, sa, "g/a", "g/b", "other/a")
	selectedConsoleExecution(t, sb)
	started := telegramExecutionReply(t, replies)
	if !strings.Contains(started, "시작 요청") {
		t.Fatal(started)
	}
	log("/run: %s; only current project snapshot selected; other project/comparison excluded", started)
	if err := sa.AddGoal(ctx, graph.Goal{ID: "late"}, []graph.Task{{GoalID: "late", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	selectedConsoleExecution(t, sa, "g/a", "g/b", "other/a")
	requests, interrupted, cancel, done := startTelegramExecution(t, a, sa)
	defer stopComparisonChild(t, cancel, done)
	awaitComparisonRequest(t, requests, done)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	task, err := sa.Task(ctx, ref)
	if err != nil || task.Status != graph.Running {
		t.Fatal(task, err)
	}
	control, err := sa.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sa.SetExecutionAutoStart(ctx, true, control.Generation); err != nil {
		t.Fatal(err)
	}
	send(42, "/stop")
	stopped := telegramExecutionReply(t, replies)
	if !strings.Contains(stopped, "중단·정리 확인 중") {
		t.Fatal(stopped)
	}
	checkTelegramExecutionStopped(t, sa, ref, interrupted)
	selectedConsoleExecution(t, sb)
	log("/stop: %s; active fake provider cancelled; g/a paused; all selections cleared; auto OFF; other project unchanged", stopped)
}

func telegramExecutionReply(t *testing.T, replies <-chan string) string {
	if len(replies) != 1 {
		t.Fatal("expected exactly one Telegram reply", len(replies))
	}
	return <-replies
}

func checkTelegramExecutionStopped(t *testing.T, s *store.Store, ref graph.TaskRef, interrupted <-chan struct{}) {
	select {
	case <-interrupted:
	case <-time.After(5 * time.Second):
		t.Fatal("/stop drained instead of cancelling the running provider")
	}
	waitTelegramPaused(t, s, ref)
	selected, err := s.TaskExecution(context.Background(), ref)
	if err != nil || selected.Selected {
		t.Fatal(selected, err)
	}
	control, err := s.ExecutionControl(context.Background())
	if err != nil || control.AutoStart {
		t.Fatal(control, err)
	}
	selectedConsoleExecutionAfterStop(t, s)
}

func startTelegramExecution(t *testing.T, project string, s *store.Store) (<-chan codex.Request, <-chan struct{}, context.CancelFunc, <-chan error) {
	gitTest(t, project, "init", "-b", "main")
	gitTest(t, project, "config", "user.name", "Test")
	gitTest(t, project, "config", "user.email", "test@local")
	writeTestFile(t, filepath.Join(project, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(project, "theora.gate.json"), `{"commands":[["go","version"]]}`)
	gitTest(t, project, "add", ".gitignore", "theora.gate.json")
	gitTest(t, project, "commit", "-m", "Telegram fixture")
	repo, err := gitops.Open(context.Background(), project, "main")
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan codex.Request, 4)
	interrupted := make(chan struct{}, 4)
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		requests <- req
		<-ctx.Done()
		interrupted <- struct{}{}
		return codex.Response{}, ctx.Err()
	})
	cfg := config.Default(project, config.DefaultRoles(project))
	role := engine.Role{Provider: "codex", Model: "fake-telegram", ContextTokens: 166667}
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{},
		Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		ProjectPath: project, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }}
	state, err := readRunState(project)
	if err != nil {
		t.Fatal(err)
	}
	deps.ParentState = state["parent"]
	deps.Limits.MaxParallelTasks = 1
	deps.Limits.TickInterval = 5 * time.Millisecond
	cancel, done := startComparisonChild(t, deps)
	return requests, interrupted, cancel, done
}

func waitTelegramPaused(t *testing.T, s *store.Store, ref graph.TaskRef) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		task, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == graph.Paused {
			runs, err := s.Runs(ctx, ref, nil)
			if err != nil || len(runs) == 0 || runs[len(runs)-1].FinishedAt.IsZero() {
				t.Fatal(runs, err)
			}
			return
		}
		if err := (clock{}).Wait(ctx, 5*time.Millisecond); err != nil {
			break
		}
	}
	t.Fatal("running Task never became paused after /stop")
}

func selectedConsoleExecutionAfterStop(t *testing.T, s *store.Store) {
	tasks, err := s.Tasks(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
		if err != nil || state.Selected {
			t.Fatal(task, state, err)
		}
	}
}

func TestTelegramBackoff(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	var offsets []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Timeout int
			Offset  int64
			Allowed []string `json:"allowed_updates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Timeout != 50 || !reflect.DeepEqual(req.Allowed, []string{"message"}) {
			t.Errorf("poll request: %+v", req)
		}
		calls++
		offsets = append(offsets, req.Offset)
		switch calls {
		case 9:
			fmt.Fprint(w, `{"ok":true,"result":[{"update_id":17,"message":{"chat":{"id":42,"type":"private","first_name":"Tester"},"text":"hello"}}]}`)
		case 11:
			w.WriteHeader(401)
		default:
			w.WriteHeader(502)
		}
	}))
	defer server.Close()
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals())
	b.cfg.Token = "test"
	var delays []time.Duration
	ch, take, remove := b.signals.subscribe()
	defer remove()
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.poll(ctx, s, func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil })
	}()
	for b.public()["error"] != "토큰 거부" {
		select {
		case <-ch:
			take()
		case <-time.After(3 * time.Second):
			t.Fatal("poll did not pause")
		}
	}
	cancel()
	<-done
	want := []time.Duration{5, 10, 20, 40, 80, 160, 300, 300, 5}
	for i := range want {
		want[i] *= time.Second
	}
	if !reflect.DeepEqual(delays, want) {
		t.Fatal(delays, want)
	}
	if offsets[9] != 18 || offsets[10] != 18 || b.public()["error"] != "토큰 거부" {
		t.Fatal(offsets, b.public())
	}
	if b.pending == nil || b.pending.ID != 42 {
		t.Fatal(b.public())
	}
	// A rejected token makes no further network requests until replacement.
	callsBefore := calls
	stopped, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	b.poll(stopped, s, func(context.Context, time.Duration) error { t.Error("unexpected retry"); return nil })
	if calls != callsBefore {
		t.Fatal(calls)
	}
}

func TestTelegramPollingStopsAndReconfigures(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan string, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			fmt.Fprint(w, `{"ok":true,"result":{"id":1,"is_bot":true}}`)
			return
		}
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		entered <- r.URL.Path
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() { close(release); server.Close() }()
	b := newTelegram(ctx, dir, testWakeAddress(t), server.URL, newConsoleSignals())
	b.cfg.Token = "first"
	done := make(chan struct{})
	go func() { defer close(done); b.poll(ctx, s, (clock{}).Wait) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no long poll")
	}
	if _, _, err := b.action(ctx, "/telegram/token", []byte(`{"token":"second"}`), s); err != nil {
		t.Fatal(err)
	}
	select {
	case path := <-entered:
		if !strings.Contains(path, "second") {
			t.Fatal(path)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("old poll not canceled")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poll not stopped")
	}
}

func TestTelegramRunControl(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	wake, accepted := quotaListener(t)
	b.wake = wake
	writeTestFile(t, filepath.Join(b.project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	ctx := context.Background()
	for i, tc := range []struct{ command, mode, line string }{
		{"/run", store.ControlRunning, "실행 상태: 실행 중"},
		{"/stop", store.ControlDraining, "실행 상태: 종료 중"},
		{"/halt", store.ControlStopped, "실행 상태: 정지"},
	} {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: tc.command}})
		if len(api.sends) != i+1 || api.sends[i]["text"] != tc.line {
			t.Fatal(api.sends)
		}
		c, err := s.RunControl(ctx)
		if err != nil || c != (store.RunControl{Mode: tc.mode}) {
			t.Fatal(c, err)
		}
		awaitSignal(t, accepted)
	}
	if _, err := os.Stat(runtimePath(b.project, "halt")); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/status"}})
	if !strings.HasPrefix(api.sends[3]["text"].(string), "실행 상태: 정지\n") {
		t.Fatal(api.sends[3])
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/help"}})
	for _, command := range []string{"/run:", "/stop:", "/halt:"} {
		if !strings.Contains(api.sends[4]["text"].(string), command) {
			t.Fatal(api.sends[4])
		}
	}
	checkTelegramControlErrors(t, b, s, api, accepted)
}

func checkTelegramControlErrors(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, accepted <-chan struct{}) {
	ctx := context.Background()
	// Unauthorized chats cannot change persisted state or send a reply.
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 99}, Text: "/run"}})
	c, err := s.RunControl(ctx)
	if err != nil || c.Mode != store.ControlStopped || len(api.sends) != 5 {
		t.Fatal(c, err, api.sends)
	}
	if err := os.Remove(filepath.Join(b.project, ".theora", "data", "run.lock")); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/run"}})
	if len(api.sends) != 6 || api.sends[5]["text"] != "엔진이 꺼져 있다" {
		t.Fatal(api.sends)
	}
	c, err = s.RunControl(ctx)
	if err != nil || c.Mode != store.ControlStopped {
		t.Fatal(c, err)
	}
	select {
	case <-accepted:
		t.Fatal("rejected Telegram command sent wake")
	default:
	}
}

func TestTelegramStatusMessage(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	telegramAsked(t, s)
	telegramEscalate(t, s)
	finishConsoleMaestro(t, s, "t", `{"action":"reply","text":"Waiting for human"}`)
	ctx := context.Background()
	now := time.Now()
	if err := s.SaveQuota(ctx, "codex", store.Quota{Windows: []store.QuotaWindow{{Label: "1주", UsedPercent: 88, ResetsAt: now.Add(time.Hour)}}}, now); err != nil {
		t.Fatal(err)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{Chat: telegramChat{ID: 42}, Text: "/status"}})
	text := api.sends[0]["text"].(string)
	for _, part := range []string{"엔진 stopped", "받은편지함 1개", "T-4 어느 쪽?", "codex 1주 88.0%", "리셋", "관측"} {
		if !strings.Contains(text, part) {
			t.Fatal(part, text)
		}
	}
	for i := 0; i < 80; i++ {
		id := fmt.Sprintf("g%d", i)
		if err := s.AddGoal(ctx, graph.Goal{ID: id, Title: id}, []graph.Task{{GoalID: id, ID: "t", Title: "Task", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
			t.Fatal(err)
		}
		ref := graph.TaskRef{GoalID: id, ID: "t"}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		run, err := s.StartRun(ctx, store.Run{GoalID: id, TaskID: "t", Attempt: 1, Stage: "implement", StartedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, run, "failed", graph.NeedsInput, `{}`, store.Usage{}, now); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: strings.Repeat("한", 100), MaxAttempts: 1})
		maestro, err := s.StartRun(ctx, store.Run{GoalID: id, TaskID: "t", Attempt: 1, Stage: "maestro", StartedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, maestro, "succeeded", "", `{"action":"escalate","to":"human","reason":"Human choice"}`, store.Usage{}, now); err != nil {
			t.Fatal(err)
		}
	}
	text, err := telegramStatus(ctx, s, b.project, now)
	if err != nil || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 4000 || !strings.Contains(text, "… 외 ") {
		t.Fatal(err, text)
	}
}

func TestTelegramTokenNeverLogged(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	var logs bytes.Buffer
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(logger)
	token := "secret-test-token"
	api.status = 401
	_, code, err := b.action(context.Background(), "/telegram/token", []byte(`{"token":"secret-test-token"}`), s)
	if code != 400 || err == nil || strings.Contains(err.Error(), token) {
		t.Fatal(code, err)
	}
	control := newConsoleControl(b.ctx, b.project, b.wake, b.signals)
	control.telegram = b
	handler := uiHandlerControl(s, b.project, "127.0.0.1:1234", b.wake, b.signals, control)
	for _, body := range []string{`{"token":"secret-test-token"}`, `{"secret-test-token":true}`, `{"token":3}`, `{"token":"bad/secret-test-token"}`} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:1234/telegram/token", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if strings.Contains(out.Body.String(), token) {
			t.Fatal(out.Body.String())
		}
	}
	// A transport error contains the full credential-bearing URL internally.
	b.base = "http://127.0.0.1:1"
	err = b.call(context.Background(), token, "getMe", consoleRow{}, nil)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b.public())
	if strings.Contains(string(raw), token) || strings.Contains(logs.String(), token) {
		t.Fatal("credential exposed")
	}
}
