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
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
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
		t.Run(purpose, func(t *testing.T) {
			t.Parallel()
			f, old := relevantFixture(t)
			next := passingLessonJudge()
			choice := &judgeChoice{Judge: old, settings: config.Judge{Provider: "typesafe", Model: "old"}}
			choice.afterSnapshot = func() {
				choice.Judge = next
				choice.settings = config.Judge{Provider: "codex", Model: "next", MonthlyUSDCap: .000001}
			}
			f.deps.Judge = choice
			f.e = New(f.deps)
			a := f.e.newAttempt(f.task("t1"), nil)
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
		})
	}
}

func snapshotSelection(t *testing.T, f *fixture, a *attemptState, purpose string) *judgeInputNote {
	var err error
	var input *judgeInputNote
	switch purpose {
	case "relevant_files":
		note := relevantNote{}
		_, err = f.e.relevantAnswers(f.ctx, a, []codex.JudgeQuestion{{ID: "file"}}, &note, f.clock.Now())
		input = note.Input
	case "lessons":
		note := lessonsGiven{}
		_, err = f.e.lessonScores(f.ctx, a, []lessonType{{id: "lesson"}}, &note)
		input = note.Input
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
	if err := db.QueryRowContext(f.ctx, `SELECT group_concat(model, ',') FROM (SELECT model FROM judge_usage ORDER BY rowid)`).Scan(&models); err != nil || models != want {
		t.Fatalf("recorded models=%q want %q: %v", models, want, err)
	}
}

func caseJudgeModeSwitch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		provider string
		late     bool
	}{{"typesafe", false}, {"typesafe", true}, {"codex", false}} {
		t.Run(fmt.Sprintf("%s/late=%t", tc.provider, tc.late), func(t *testing.T) {
			t.Parallel()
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
		})
	}
}

func caseJudgeOldSnapshotAdmission(t *testing.T) {
	t.Parallel()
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
		t.Run(fmt.Sprintf("late=%t", late), func(t *testing.T) {
			t.Parallel()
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
		})
	}
}

func caseJudgePurpose(t *testing.T) {
	t.Parallel()
	for _, settings := range []config.Judge{{Provider: "codex", Model: "chat"}, {Provider: "typesafe", Model: "local", URL: "http://localhost/"}} {
		t.Run(settings.Model, func(t *testing.T) {
			t.Parallel()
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
		})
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
	for _, settings := range []config.Judge{{Provider: "codex", Model: "chat"}, {Provider: "typesafe", Model: "jev"}} {
		for _, mode := range []string{"success", "error", "cancelled"} {
			t.Run(settings.Model+"/"+mode, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t, oneTask(), nil)
				ctx, cancel := context.WithCancel(f.ctx)
				defer cancel()
				var wantErr error
				if mode == "error" {
					wantErr = errors.New("judge request failed")
				} else if mode == "cancelled" {
					wantErr = context.Canceled
				}
				j := codex.Judge{Batch: func(context.Context, any, map[string]codex.JudgeImage, []codex.JudgeQuestion) ([]byte, codex.JudgeUsage, error) {
					if mode == "cancelled" {
						cancel()
					}
					return []byte(`{"answer":0.8}`), codex.JudgeUsage{Requests: 1, InputTokens: 70, OutputTokens: 23}, wantErr
				}}
				f.deps.Judge = &judgeChoice{Judge: j, settings: settings}
				f.e = New(f.deps)
				err := f.e.judgeCall(ctx, "memory", "g1", "t1", 0, func(ctx context.Context, judge Judge, _ *config.Judge) (codex.JudgeUsage, error) {
					_, usage, err := judge.Nouls(ctx, "request", []codex.JudgeQuestion{{ID: "answer"}})
					return usage, err
				})
				if !errors.Is(err, wantErr) {
					t.Fatalf("judge result=%v want %v", err, wantErr)
				}
				checkJudgeOutputUsage(t, f, settings, wantErr)
			})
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
	for _, goal := range []string{"", "g1"} {
		rows, err := f.db.JudgeUsageBy(f.ctx, goal)
		id := "g1"
		if goal != "" {
			id = "t1"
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
	var output int
	var text, model string
	wantText := ""
	if wantErr != nil {
		wantText = wantErr.Error()
	}
	if err := db.QueryRowContext(f.ctx, `SELECT output_tokens,error,model FROM judge_usage`).Scan(&output, &text, &model); err != nil || output != 23 || text != wantText || model != settings.ModelID() {
		t.Fatalf("judge row output=%d error=%q model=%q: %v", output, text, model, err)
	}
	checkJudgeUsageRow(t, db, settings, wantErr, f.ctx)
}

// One judge call is one usage row: purpose is the stage, and a Jev judge records its estimate.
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
	if rows != 1 || stage != "memory" || provider != settings.Provider || model != settings.Model ||
		input != 70 || output != 23 || status != wantStatus || estimated != wantCost {
		t.Fatalf("judge usage rows=%d stage=%q provider=%q model=%q input=%d output=%d status=%v estimated=%v want cost %v",
			rows, stage, provider, model, input, output, status, estimated, wantCost)
	}
}

type spendingChoice struct {
	*judgeChoice
	posted store.JudgeSpend
	spend  *store.JudgeSpend
	err    error
	after  func()
}

func (j *spendingChoice) Snapshot() (Judge, *config.Judge) {
	copy := *j
	judge, settings := j.judgeChoice.Snapshot()
	copy.judgeChoice = judge.(*judgeChoice)
	copy.spend = nil
	return &copy, settings
}

func (j *spendingChoice) JudgeSpend() *store.JudgeSpend { return j.spend }

func (j *spendingChoice) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	if errors.Is(j.err, ErrJudgeOff) {
		return nil, codex.JudgeUsage{}, j.err
	}
	answers, usage, err := j.Judge.Nouls(ctx, state, qs)
	j.spend = &j.posted
	j.after()
	return answers, usage, errors.Join(err, j.err)
}

func caseJudgeSpendAudit(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "transmission_error", "central_write_error", "cancelled", "central_unauthorized", "admission_off"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			var wantErr error
			switch mode {
			case "transmission_error":
				wantErr = errors.New("judge transport failed")
			case "central_write_error":
				wantErr = errors.New("central spend write failed")
			case "cancelled":
				wantErr = context.Canceled
			case "central_unauthorized":
				wantErr = errors.Join(errors.New("central spend write failed"), &judgeKeyError{error: &codex.JudgeStatusError{Status: http.StatusUnauthorized}, key: "current"})
			case "admission_off":
				wantErr = fmt.Errorf("PC admission unavailable: %w", ErrJudgeOff)
			}
			f.write(".theora/data/run.state", "{}")
			j := &testJudge{}
			choice := &spendingChoice{judgeChoice: &judgeChoice{Judge: j, settings: config.Judge{Provider: "typesafe", Model: "jev-test", MonthlyUSDCap: .001}, revision: "current"},
				posted: store.JudgeSpend{Key: "call-" + mode, At: f.clock.Now().Add(12345 * time.Nanosecond), EstimatedUSD: .003}, err: wantErr}
			choice.after = func() {
				f.clock.advance(31 * 24 * time.Hour)
				if mode == "cancelled" {
					cancel()
				}
			}
			if err := f.db.AddJudgeUsage(f.ctx, store.JudgeUsage{At: f.clock.Now(), Purpose: "memory", Model: "typesafe:jev-test", Requests: 1, InputTokens: 1000000000}); err != nil {
				t.Fatal(err)
			}
			f.deps.Judge = choice
			f.e = New(f.deps)
			err := f.e.judgeCall(ctx, "memory", "g1", "t1", 0, func(ctx context.Context, judge Judge, _ *config.Judge) (codex.JudgeUsage, error) {
				_, usage, err := judge.Nouls(ctx, "request", []codex.JudgeQuestion{{ID: "answer"}})
				return usage, err
			})
			if !errors.Is(err, wantErr) {
				t.Fatalf("result=%v want %v", err, wantErr)
			}
			checkJudgeSpendAudit(t, f, choice, j, mode, wantErr)
		})
	}
}

func checkJudgeSpendAudit(t *testing.T, f *fixture, choice *spendingChoice, j *testJudge, mode string, wantErr error) {
	audit, err := store.ReadJudgeAudit(f.ctx, filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if choice.spend != nil {
		t.Fatal("cost data leaked out of the request snapshot")
	}
	if mode == "admission_off" {
		if len(audit) != 1 || j.calls != 0 {
			t.Fatalf("admission skip sent or recorded usage: calls=%d audit=%+v", j.calls, audit)
		}
		return
	}
	if len(audit) != 2 || j.calls != 1 {
		t.Fatalf("PC boundary blocked by project cap or audit missing: calls=%d audit=%+v", j.calls, audit)
	}
	row := audit[1]
	if row.Spend == nil || row.Spend.Key != choice.posted.Key || !row.Spend.At.Equal(choice.posted.At) || row.Spend.EstimatedUSD != choice.posted.EstimatedUSD {
		t.Fatalf("snapshot cost metadata lost: %+v want %+v", row.Spend, choice.posted)
	}
	text := ""
	if wantErr != nil {
		text = wantErr.Error()
	}
	want := store.JudgeUsage{At: f.clock.Now(), Purpose: "memory", GoalID: "g1", TaskID: "t1", Model: "typesafe:jev-test", Requests: 1, InputTokens: 99, Error: text}
	row.Spend = nil
	if row.JudgeUsage != want {
		t.Fatalf("usage record lost call context: %+v want %+v", row.JudgeUsage, want)
	}
	if (readState(t, f).JudgeUnauthorized != nil) != (mode == "central_unauthorized") {
		t.Fatal("combined error lost 401 state")
	}
}

func caseJudgeMonthlyCap(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)

	choice := &judgeChoice{Judge: j, settings: config.Judge{Provider: "typesafe", Model: "jev-test", MonthlyUSDCap: .001}}
	f.deps.Judge = choice
	f.e = New(f.deps)
	spent := store.JudgeUsage{At: f.clock.Now(), Purpose: "relevant_files", GoalID: "g1", TaskID: "t1", Model: "jev-test", Requests: 1, InputTokens: 23810, OutputTokens: 900}
	if err := f.db.AddJudgeUsage(f.ctx, spent); err != nil {
		t.Fatal(err)
	}
	a := prepareRankedRelevant(t, f)
	capWarns := func() int { return strings.Count(f.log.String(), `"msg":"judge monthly cap reached"`) }
	if note := judgeNote(t, f, a); j.calls != 0 || len(sectionPaths(a.packet.RelevantFiles)) != 5 || note == nil || note.Error != "judge_cap" {
		t.Fatalf("capped month sent a request: calls=%d note=%+v", j.calls, note)
	}
	if capWarns() != 1 || !strings.Contains(f.log.String(), `"reason":"judge_cap"`) || strings.Contains(f.log.String(), "relevant files skipped") {
		t.Fatalf("first cap WARN: %s", f.log.String())
	}
	if err := nextJudgeSelection(f, a); err != nil || j.calls != 0 || capWarns() != 1 {
		t.Fatalf("second capped selection: %v calls=%d warns=%d", err, j.calls, capWarns())
	}
	checkCapModeSwitch(t, f, j, a, choice)
	checkCapNextMonth(t, f, j, a, spent)
	if capWarns() != 2 {
		t.Fatalf("cap WARN count = %d; want once per month", capWarns())
	}
}

func checkCapModeSwitch(t *testing.T, f *fixture, j *testJudge, a *attemptState, choice *judgeChoice) {
	original := choice.settings
	for i, settings := range []config.Judge{
		{Provider: "codex", Model: "chat-test", MonthlyUSDCap: original.MonthlyUSDCap},
		{Provider: "typesafe", Model: "local-test", URL: "http://localhost/", MonthlyUSDCap: original.MonthlyUSDCap},
	} {
		choice.settings = settings
		if err := nextJudgeSelection(f, a); err != nil || j.calls != i+1 || judgeNote(t, f, a).Error != "" {
			t.Fatalf("%s blocked by Jev cap: %v calls=%d", settings.Model, err, j.calls)
		}
	}
	choice.settings = original
}

func checkCapNextMonth(t *testing.T, f *fixture, j *testJudge, a *attemptState, spent store.JudgeUsage) {
	calls := j.calls
	f.clock.advance(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Sub(f.clock.Now()))
	spent.At, spent.InputTokens, spent.OutputTokens = f.clock.Now(), 23000, 1000000
	local := store.JudgeUsage{At: spent.At, Purpose: spent.Purpose, Model: "local:laya", Requests: 1, InputTokens: 1000000}
	if err := f.db.AddJudgeUsage(f.ctx, local); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AddJudgeUsage(f.ctx, spent); err != nil {
		t.Fatal(err)
	}
	if err := nextJudgeSelection(f, a); err != nil || j.calls != calls+1 || a.packet.RelevantFiles == "" {
		t.Fatalf("new month did not send: %v calls=%d", err, j.calls)
	}
	spent.InputTokens, spent.OutputTokens = 800, 0
	if err := f.db.AddJudgeUsage(f.ctx, spent); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := nextJudgeSelection(f, a); err != nil || j.calls != calls+1 {
			t.Fatalf("November cap sent: %v calls=%d", err, j.calls)
		}
	}
}

func (s *judgeServer) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.requests }

func caseJudgeStopsAfterUnauthorized(t *testing.T) {

	t.Parallel()
	f, _ := relevantFixture(t)
	server := &judgeServer{statuses: []int{429, 529, 200, 401}}
	h := httptest.NewServer(server)
	defer h.Close()
	f.deps.Judge = &judgeChoice{Judge: codex.Judge{Model: "jev-test", Key: "secret-judge-key", URL: h.URL, HTTP: h.Client()},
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
	rows, err := f.db.JudgeUsageBy(f.ctx, "g1")
	if err != nil || rows["t1"] != (store.JudgeTotal{Requests: 4, InputTokens: 70, TypeSafeInputTokens: 70, TypeSafeRows: 4}) {
		t.Fatalf("judge rows: %+v, %v", rows, err)
	}
	totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
	if err != nil || totals.Today.Requests != 4 {
		t.Fatalf("totals: %+v, %v", totals, err)
	}
	var count, runs int
	var errorsText string
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.QueryRowContext(f.ctx, `SELECT COUNT(*),SUM(run_id=? AND purpose='relevant_files' AND model='typesafe:jev-test'),group_concat(error,'|') FROM judge_usage`, a.runID).Scan(&count, &runs, &errorsText)
	if err != nil || count != 4 || runs != 4 || !strings.Contains(errorsText, "HTTP 401") || strings.Contains(errorsText, "secret-judge-key") {
		t.Fatalf("rows=%d prepare rows=%d errors=%q %v", count, runs, errorsText, err)
	}
}

func judgeNote(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	a.runID = f.runs("t1")[0].ID
	return relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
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
