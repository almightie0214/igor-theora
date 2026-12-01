package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type judgeChoice struct {
	Judge
	settings      config.Judge
	revision      string
	afterSnapshot func()
}

func (j *judgeChoice) Snapshot() (Judge, *config.Judge) {
	snapshot := *j
	if fake, ok := snapshot.Judge.(*testJudge); ok {
		fake.model = snapshot.settings.Model
	}
	after := j.afterSnapshot
	j.afterSnapshot = nil
	if after != nil {
		after()
	}
	return &snapshot, &snapshot.settings
}

func (j *judgeChoice) Ready() bool { return j.Judge != nil }
func (j *judgeChoice) Revision() string {
	if j.revision != "" {
		return j.revision
	}
	return j.settings.ModelID()
}
func (j *judgeChoice) Supports(purpose string) bool {
	return j.settings.IsJev() || purpose != "assistant_review" && purpose != "assistant_detect" && purpose != "uicheck"
}

func caseJudgeSettingsSnapshot(t *testing.T) {
	t.Parallel()
	for _, purpose := range []string{"relevant_files", "lessons", "memory"} {
		testCase := func(t *testing.T) {

			f, old := relevantFixture(t)
			next := passingSelectionJudge()
			choice := &judgeChoice{Judge: old, settings: config.Judge{Provider: "typesafe", Model: "old"}}
			choice.afterSnapshot = func() {
				choice.Judge = next
				choice.settings = config.Judge{Provider: "codex", Model: "next", MonthlyUSDCap: .000001}
			}
			f.deps.Judge = choice
			f.e = New(f.deps)
			a := f.e.newAttempt(f.task("T-1"), nil)
			a.base = f.base
			if err := f.e.prepareJudgeInput(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			for _, model := range []string{"typesafe:old", "codex:next"} {
				input := snapshotSelection(t, f, a, purpose)
				if input != nil && input.Model != model {
					t.Fatalf("input model=%q want %q", input.Model, model)
				}
			}
			if old.calls != 1 || next.calls != 1 {
				t.Fatalf("requests old=%d next=%d", old.calls, next.calls)
			}
			checkJudgeModels(t, f, "typesafe:old,codex:next")
		}
		t.Run(purpose, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func snapshotSelection(t *testing.T, f *fixture, a *attemptState, purpose string) *judgeInputNote {
	var err error
	var input *judgeInputNote
	switch purpose {
	case "relevant_files":
		note := relevantNote{}
		_, err = f.e.relevantScores(f.ctx, a, relevantPlan{judge: true, pool: []string{"file"}}, "", []codex.JudgeQuestion{{ID: "file"}}, nil, &note)
		input = note.Input
	case "lessons":
		var result rankResult
		result, err = f.e.rankCandidates(f.ctx, rankRequest{purpose: "lessons", goal: a.task.GoalID, task: a.task.ID, state: a.judgeInput.state,
			candidates: []rankCandidate{{Document: "skill guidance", Question: codex.JudgeQuestion{ID: "skill"}}}, attempt: a})
		input = result.Input
	case "memory":
		_, err = f.e.memoryScores(f.ctx, 0, "memory request", []memoryTopic{{file: "topic.md", description: "topic"}})
	}
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func checkJudgeModels(t *testing.T, f *fixture, want string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var models string
	if err := db.QueryRowContext(f.ctx, `SELECT group_concat(model, ',') FROM (SELECT provider || ':' || model AS model FROM usage WHERE kind='judge' ORDER BY id)`).Scan(&models); err != nil || models != want {
		t.Fatalf("recorded models=%q want %q: %v", models, want, err)
	}
}

func caseJudgeModeSwitch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		provider string
		late     bool
	}{{"typesafe", false}, {"typesafe", true}, {"codex", false}} {
		testCase := func(t *testing.T) {

			late := tc.late
			f, j := relevantFixture(t)
			choice := &judgeChoice{Judge: j, settings: config.Judge{Provider: tc.provider, Model: "jev-test"}}
			firstModel := choice.settings.ModelID()
			switchMode := func() { choice.settings = config.Judge{Provider: "codex", Model: "chat-test"} }
			f.write(".theora/data/run.state", "{}")
			j.run = func(_ context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
				if late {
					switchMode()
				}
				if tc.provider == "codex" {
					return nil, &codex.ErrProviderRejected{Status: http.StatusUnauthorized, Body: "chat key rejected"}
				}
				return nil, fmt.Errorf("judge HTTP 401: %w", &codex.JudgeStatusError{Status: http.StatusUnauthorized})
			}
			f.deps.Judge = choice
			f.e = New(f.deps)
			a := prepareRankedRelevant(t, f)
			if note := judgeNote(t, f, a); !strings.Contains(note.Error, "HTTP 401") {
				t.Fatal(note)
			}
			state := readState(t, f)
			if (state.JudgeUnauthorized == nil) != late {
				t.Fatalf("late=%t state=%+v", late, state)
			}
			switchMode()
			j.run = nil
			if err := nextJudgeSelection(f, a); err != nil || j.calls != 2 || judgeNote(t, f, a).Error != "" {
				t.Fatalf("chat blocked by old 401: %v calls=%d", err, j.calls)
			}
			if readState(t, f).JudgeUnauthorized != nil {
				t.Fatal("chat kept old 401 state")
			}
			checkJudgeModels(t, f, firstModel+",codex:chat-test")
		}
		t.Run(fmt.Sprintf("%s/late=%t", tc.provider, tc.late), func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseJudgeOldSnapshotAdmission(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseJudgeOldSnapshotAdmission)
}

func bubbleCaseJudgeOldSnapshotAdmission(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	old, next := &testJudge{}, &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return nil, &codex.ErrProviderRejected{Status: http.StatusUnauthorized}
	}}
	captured, release := make(chan struct{}), make(chan struct{})
	choice := &judgeChoice{Judge: old, settings: config.Judge{Provider: "codex", Model: "chat"}, revision: "first"}
	choice.afterSnapshot = func() {
		close(captured)
		select {
		case <-release:
		case <-f.ctx.Done():
		}
	}
	f.deps.Judge = choice
	f.e = New(f.deps)
	topics := []memoryTopic{{file: "topic.md", description: "topic"}}
	finished, joined := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(joined)
		_, err := f.e.memoryScores(f.ctx, 0, "old request", topics)
		finished <- err
	}()
	t.Cleanup(func() { f.cancel(); <-joined })
	select {
	case <-captured:
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
	choice.Judge, choice.revision = next, "current"
	if _, err := f.e.memoryScores(f.ctx, 0, "new request", topics); err == nil {
		t.Fatal("new credential did not return 401")
	}
	stopped := readState(t, f).JudgeUnauthorized
	if stopped == nil {
		t.Fatal("current credential 401 did not stop judging")
	}
	f.clock.advance(time.Second)
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal("old snapshot did not complete", err)
		}
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
	if _, err := f.e.memoryScores(f.ctx, 0, "current request", topics); !errors.Is(err, errJudgeUnauthorized) || next.calls != 1 || old.calls != 1 {
		t.Fatalf("old admission cleared current 401: err=%v calls old=%d current=%d", err, old.calls, next.calls)
	}
	if at := readState(t, f).JudgeUnauthorized; at == nil || !at.Equal(*stopped) {
		t.Fatalf("current 401 timestamp changed: %v want %v", at, stopped)
	}
	checkJudgeModels(t, f, "codex:chat,codex:chat")
}

type judgeKeyError struct {
	error
	key string
}

func (e *judgeKeyError) Unwrap() error       { return e.error }
func (e *judgeKeyError) KeyRevision() string { return e.key }

func caseJudgeRequestRevision(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		testCase := func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			j := &testJudge{}
			choice := &judgeChoice{Judge: j, settings: config.Judge{Provider: "codex", Model: "chat"}, revision: "initial"}
			j.run = func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
				choice.revision = "refreshed"
				if late {
					choice.revision = "external"
				}
				return nil, &judgeKeyError{error: &codex.ErrProviderRejected{Status: http.StatusUnauthorized}, key: "refreshed"}
			}
			f.write(".theora/data/run.state", "{}")
			f.deps.Judge = choice
			f.e = New(f.deps)
			topics := []memoryTopic{{file: "topic.md", description: "topic"}}
			if _, err := f.e.memoryScores(f.ctx, 0, "first request", topics); err == nil {
				t.Fatal("request did not return 401")
			}
			if at := readState(t, f).JudgeUnauthorized; (at == nil) != late || at != nil && !at.Equal(f.clock.Now()) {
				t.Fatalf("late=%t unauthorized=%v", late, at)
			}
			j.run = nil
			_, err := f.e.memoryScores(f.ctx, 0, "next request", topics)
			if late && (err != nil || j.calls != 2) || !late && (!errors.Is(err, errJudgeUnauthorized) || j.calls != 1) {
				t.Fatalf("late=%t request credential not honored: err=%v calls=%d", late, err, j.calls)
			}
		}
		t.Run(fmt.Sprintf("late=%t", late), func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseJudgePurpose(t *testing.T) {
	t.Parallel()
	for _, settings := range []config.Judge{{Provider: "codex", Model: "chat"}, {Provider: "typesafe", Model: "local", URL: "http://localhost/"}} {
		testCase := func(t *testing.T) {

			f, j := relevantFixture(t)
			f.deps.Judge = &judgeChoice{Judge: j, settings: settings}
			f.e = New(f.deps)
			if _, err := f.e.reviewAssistant(f.ctx, 0, "write the file", agent.AssistantAsk{Kind: "write"}); !errors.Is(err, ErrJudgeOff) {
				t.Fatalf("review=%v", err)
			}
			if _, err := f.e.detectAssistant(f.ctx, 0, "tool result"); !errors.Is(err, ErrJudgeOff) {
				t.Fatalf("detect=%v", err)
			}
			totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
			if err != nil || totals.All.Requests != 0 || j.calls != 0 {
				t.Fatalf("unsupported purpose sent or recorded: %+v calls=%d %v", totals, j.calls, err)
			}
		}
		t.Run(settings.Model, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func assistantModeJudge(mode string) Judge {
	switch mode {
	case "chat judge":
		return &judgeChoice{Judge: &testJudge{}, settings: config.Judge{Provider: "codex", Model: "chat"}}
	case "local judge":
		return &judgeChoice{Judge: &testJudge{}, settings: config.Judge{Provider: "typesafe", Model: "local", URL: "http://localhost/"}}
	default:
		return &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
			return nil, errors.New("judge unavailable")
		}}
	}
}

func caseJudgeOutputUsage(t *testing.T) {
	t.Parallel()
	for _, settings := range []config.Judge{{Provider: "codex", Model: "chat"}, {Provider: "typesafe", Model: "jev"}, {Provider: "typesafe", Model: "laya", URL: "http://localhost:8000/"}} {
		for _, mode := range []string{"success", "error", "cancelled", "admission_off"} {
			testCase := func(t *testing.T) {

				f := newFixture(t, oneTask(), nil)
				ctx, cancel := context.WithCancel(f.ctx)
				defer cancel()
				var wantErr error
				if mode == "error" {
					wantErr = errors.New("judge request failed")
				} else if mode == "cancelled" {
					wantErr = context.Canceled
				} else if mode == "admission_off" {
					wantErr = ErrJudgeOff
				}
				j := codex.Judge{Batch: func(context.Context, any, map[string]codex.JudgeImage, []codex.JudgeQuestion) ([]byte, []codex.RequestUsage, error) {
					if mode == "cancelled" {
						cancel()
					}
					return []byte(`{"answer":0.8}`), []codex.RequestUsage{{Model: settings.Model, Usage: codex.Usage{Input: 70, Output: 23, Known: codex.UsageKnown{Input: true, Output: true}}, Failed: wantErr != nil}}, wantErr
				}}
				f.deps.Judge = &judgeChoice{Judge: j, settings: settings}
				f.e = New(f.deps)
				err := f.e.judgeCall(ctx, "memory", "G-1", "T-1", 0, func(ctx context.Context, judge Judge, _ *config.Judge) ([]codex.RequestUsage, error) {
					_, usage, err := judge.Nouls(ctx, "request", []codex.JudgeQuestion{{ID: "answer"}})
					return usage, err
				})
				if !errors.Is(err, wantErr) {
					t.Fatalf("judge result=%v want %v", err, wantErr)
				}
				if mode == "admission_off" {
					totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
					if err != nil || totals.All != (store.JudgeTotal{}) {
						t.Fatalf("admission skip recorded usage: %+v %v", totals, err)
					}
					return
				}
				checkJudgeOutputUsage(t, f, settings, wantErr)
			}
			t.Run(settings.Model+"/"+mode, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
		}
	}
}

func checkJudgeOutputUsage(t *testing.T, f *fixture, settings config.Judge, wantErr error) {
	want := store.JudgeTotal{Requests: 1, InputTokens: 70, OutputTokens: 23}
	if settings.IsJev() {
		want.TypeSafeInputTokens, want.TypeSafeRows = 70, 1
	}
	totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
	if err != nil || totals != (store.JudgeTotals{Today: want, Month: want, All: want}) {
		t.Fatalf("judge totals=%+v want %+v: %v", totals, want, err)
	}
	for _, goal := range []string{"", "G-1"} {
		rows, err := f.db.JudgeUsageBy(f.ctx, goal)
		id := "G-1"
		if goal != "" {
			id = "T-1"
		}
		if err != nil || len(rows) != 1 || rows[id] != want {
			t.Fatalf("judge usage by %q=%+v want %+v: %v", goal, rows, want, err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkJudgeUsageRow(t, db, settings, wantErr, f.ctx)
}

// The usage row names the provider the call actually used: a local server is not TypeSafe.
func judgeProvider(settings config.Judge) string {
	provider, _, _ := strings.Cut(settings.ModelID(), ":")
	return provider
}

// A reported Jev request carries its estimate independently of the enclosing call.
func checkJudgeUsageRow(t *testing.T, db *sql.DB, settings config.Judge, wantErr error, ctx context.Context) {
	var rows, input, output int
	var stage, provider, model string
	var status sql.NullString
	var estimated sql.NullFloat64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),MAX(stage),MAX(provider),MAX(model),MAX(input),MAX(output),MAX(status),MAX(estimated_usd)
	 FROM usage WHERE kind='judge'`).Scan(&rows, &stage, &provider, &model, &input, &output, &status, &estimated); err != nil {
		t.Fatal(err)
	}
	wantStatus := sql.NullString{}
	if wantErr != nil {
		wantStatus = sql.NullString{String: "failed", Valid: true}
	}
	wantCost := sql.NullFloat64{}
	if settings.IsJev() {
		wantCost = sql.NullFloat64{Float64: settings.Cost(70), Valid: true}
	}
	if rows != 1 || stage != "memory" || provider != judgeProvider(settings) || model != settings.Model ||
		input != 70 || output != 23 || status != wantStatus || estimated != wantCost {
		t.Fatalf("judge usage rows=%d stage=%q provider=%q model=%q input=%d output=%d status=%v estimated=%v want cost %v",
			rows, stage, provider, model, input, output, status, estimated, wantCost)
	}
}

func (s *judgeServer) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.requests }

func caseJudgeStopsAfterUnauthorized(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubbleCaseJudgeStopsAfterUnauthorized)
}

func bubbleCaseJudgeStopsAfterUnauthorized(t *testing.T) {

	f, _ := relevantFixture(t)
	server := &judgeServer{statuses: []int{429, 529, 200, 401}}
	h := f.network.server(t, server)
	f.deps.Judge = &judgeChoice{Judge: codex.Judge{Model: "jev-test", Key: "secret-judge-key", URL: h.URL, HTTP: f.network.client(t)},
		settings: config.Judge{Provider: "typesafe", Model: "jev-test"}}
	f.e = New(f.deps)
	a := prepareRankedRelevant(t, f)
	for i, want := range []string{"HTTP 429", "HTTP 529", "", "HTTP 401", "judge_unauthorized", "judge_unauthorized"} {
		if i > 0 {
			if err := nextJudgeSelection(f, a); err != nil {
				t.Fatal(err)
			}
		}
		note := judgeNote(t, f, a)
		if note == nil || !strings.Contains(note.Error, want) || len(sectionPaths(a.packet.RelevantFiles)) != 5 {
			t.Fatalf("selection %d: note=%+v section=%q", i, note, a.packet.RelevantFiles)
		}
		if sent := min(i+1, 4); server.count() != sent {
			t.Fatalf("selection %d: requests=%d want %d", i, server.count(), sent)
		}
	}
	state := readState(t, f)
	if state.JudgeUnauthorized == nil || !state.JudgeUnauthorized.Equal(f.clock.Now()) {
		t.Fatalf("run.state omitted judge 401: %+v", state)
	}
	checkJudgeRows(t, f, a)

	f.e = New(f.deps)
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 5 || a.packet.RelevantFiles == "" {
		t.Fatalf("new engine did not judge: %v requests=%d", err, server.count())
	}
	checkJudgeStateReset(t, f)
}

func checkJudgeStateReset(t *testing.T, f *fixture) {
	path := filepath.Join(f.dir, ".theora", "data", "run.state")
	old := `{"parent":{"pid":7},"last_restart":{"at":"2026-10-01T00:00:00Z","reason":"rebuild: x"},"judge_unauthorized":"2026-10-01T00:00:00Z"}`
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	f.e = New(f.deps)
	_ = f.e.Run(ctx)
	data, err := os.ReadFile(path)
	var state map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &state) != nil {
		t.Fatalf("run.state: %s %v", data, err)
	}
	if _, ok := state["judge_unauthorized"]; ok || string(state["parent"]) != `{"pid":7}` || state["last_restart"] == nil {
		t.Fatalf("new child kept judge 401 or lost keys: %s", data)
	}
}

func checkJudgeRows(t *testing.T, f *fixture, a *attemptState) {
	rows, err := f.db.JudgeUsageBy(f.ctx, "G-1")
	if err != nil || rows["T-1"] != (store.JudgeTotal{Requests: 4, InputTokens: 70, TypeSafeInputTokens: 70, TypeSafeRows: 4}) {
		t.Fatalf("judge rows: %+v, %v", rows, err)
	}
	totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
	if err != nil || totals.Today.Requests != 4 {
		t.Fatalf("totals: %+v, %v", totals, err)
	}
	var count, runs int
	var failed int
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.QueryRowContext(f.ctx, `SELECT COUNT(*),SUM(run_id=? AND stage='relevant_files' AND provider='typesafe' AND model='jev-test'),SUM(status='failed') FROM usage WHERE kind='judge'`, a.runID).Scan(&count, &runs, &failed)
	if err != nil || count != 4 || runs != 4 || failed != 3 {
		t.Fatalf("rows=%d prepare rows=%d failed=%d %v", count, runs, failed, err)
	}
}

func judgeNote(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	a.runID = f.runs("T-1")[0].ID
	return relevantFromEvents(relevantEvents(t, f, f.runs("T-1")[0]))
}

func nextJudgeSelection(f *fixture, a *attemptState) error {
	a.task.Attempt++
	return f.e.selectRelevant(f.ctx, a)
}

type judgeServer struct {
	mu       sync.Mutex
	statuses []int
	requests int
}

func (s *judgeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Questions map[string]any `json:"questions"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	status := http.StatusOK
	if s.requests < len(s.statuses) {
		status = s.statuses[s.requests]
	}
	s.requests++
	s.mu.Unlock()
	if status != http.StatusOK {
		http.Error(w, `{"error":"no"}`, status)
		return
	}
	answers := map[string]any{}
	for id := range body.Questions {
		answers[id] = map[string]float64{"noul": .6}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": 70}})
}

func caseJudgeRequestRows(t *testing.T) {
	t.Parallel()
	known := codex.UsageKnown{Input: true, Output: true}
	for _, tc := range []struct {
		name   string
		items  []codex.RequestUsage
		err    error
		tokens int64
	}{
		{"fallback", []codex.RequestUsage{{Model: "jev-preview", Failed: true}, {Model: "jev-latest", Usage: codex.Usage{Input: 7, Output: 4, Known: known}}}, nil, 7},
		{"partial cancellation", []codex.RequestUsage{{Model: "jev-preview", Usage: codex.Usage{Input: 5, Known: codex.UsageKnown{Input: true}}}, {Model: "jev-preview", Failed: true}, {Model: "jev-preview", Failed: true}}, context.Canceled, 5},
		{"no response", nil, errors.New("no response"), 0},
		{"off", nil, ErrJudgeOff, 0},
		{"post-response failure", []codex.RequestUsage{{Model: "jev-latest", Usage: codex.Usage{Input: 0, Output: 4, Known: known}}}, errors.New("answer missing"), 0},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			settings := config.Judge{Provider: "typesafe", Model: "jev-preview"}
			f.e.deps.Judge = &judgeChoice{Judge: &testJudge{}, settings: settings}
			err := f.e.judgeCall(f.ctx, "memory", "G-1", "T-1", 0, func(context.Context, Judge, *config.Judge) ([]codex.RequestUsage, error) {
				return tc.items, tc.err
			})
			if !errors.Is(err, tc.err) {
				t.Fatalf("call error=%v want %v", err, tc.err)
			}
			checkRequestUsageRows(t, f, tc.items, settings)
			totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
			if err != nil || totals.All.Requests != int64(len(tc.items)) || totals.All.InputTokens != tc.tokens {
				t.Fatalf("totals=%+v err=%v", totals, err)
			}
			month, err := f.db.JudgeMonthUSD(f.ctx, f.clock.Now())
			if err != nil || month != settings.Cost(tc.tokens) {
				t.Fatalf("month=%v want=%v err=%v", month, settings.Cost(tc.tokens), err)
			}
		}))
	}
}

func checkRequestUsageRows(t *testing.T, f *fixture, items []codex.RequestUsage, settings config.Judge) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(f.ctx, `SELECT model,input,output,estimated_usd,COALESCE(status,'') FROM usage WHERE kind='judge' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for _, item := range items {
		if !rows.Next() {
			t.Fatal("missing request row", rows.Err())
		}
		var model, status string
		var input, output sql.NullInt64
		var cost sql.NullFloat64
		if err := rows.Scan(&model, &input, &output, &cost, &status); err != nil {
			t.Fatal(err)
		}
		gotKnown := codex.UsageKnown{Input: input.Valid, Output: output.Valid}
		wantKnown := codex.UsageKnown{Input: item.Usage.Known.Input, Output: item.Usage.Known.Output}
		if model != item.Model || gotKnown != wantKnown || cost.Valid != item.Usage.Known.Input || (status == "failed") != item.Failed {
			t.Fatalf("request=%+v row=%q %v %v %v %q", item, model, input, output, cost, status)
		}
		checkRequestValues(t, item, settings, input, output, cost)
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatal("unexpected usage row", rows.Err())
	}
}

func checkRequestValues(t *testing.T, item codex.RequestUsage, settings config.Judge, input, output sql.NullInt64, cost sql.NullFloat64) {
	t.Helper()
	if input.Valid && (input.Int64 != int64(item.Usage.Input) || cost.Float64 != settings.Cost(input.Int64)) {
		t.Fatalf("reported input lost: request=%+v input=%v cost=%v", item, input, cost)
	}
	if output.Valid && output.Int64 != int64(item.Usage.Output) {
		t.Fatalf("reported output lost: request=%+v output=%v", item, output)
	}
}

func passingSelectionJudge() *testJudge {
	return &testJudge{run: func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
		answers := map[string]float64{}
		for _, q := range qs {
			answers[q.ID] = .9
		}
		return answers, nil
	}}
}
