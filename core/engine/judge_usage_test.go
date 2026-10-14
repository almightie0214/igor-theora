package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// judgeNote reads the latest selection note of the prepare run, which later
// direct selections in these tests also write to.
func judgeNote(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	a.runID = f.runs("t1")[0].ID
	return relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
}

// Admission probes need distinct attempts: repeated prepare in one attempt now
// reuses its selection. Keep the shared run id for the existing usage assertions.
func nextJudgeSelection(f *fixture, a *attemptState) error {
	a.task.Attempt++
	return f.e.selectRelevant(f.ctx, a)
}

func TestJudgeMonthlyCap(t *testing.T) {
	t.Parallel()
	f, j := relevantFixture(t)
	// $0.001 at the default $0.042 per million input tokens is 23,810 tokens.
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-test", MonthlyUSDCap: .001}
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
	checkCapNextMonth(t, f, j, a, spent)
	if capWarns() != 2 {
		t.Fatalf("cap WARN count = %d; want once per month", capWarns())
	}
}

// checkCapNextMonth sends again in a new month until that month reaches the cap.
func checkCapNextMonth(t *testing.T, f *fixture, j *testJudge, a *attemptState, spent store.JudgeUsage) {
	// Output tokens are free: below the cap by input alone, a request is sent.
	f.clock.advance(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Sub(f.clock.Now()))
	spent.At, spent.InputTokens, spent.OutputTokens = f.clock.Now(), 23000, 1000000
	if err := f.db.AddJudgeUsage(f.ctx, spent); err != nil {
		t.Fatal(err)
	}
	if err := nextJudgeSelection(f, a); err != nil || j.calls != 1 || a.packet.RelevantFiles == "" {
		t.Fatalf("new month did not send: %v calls=%d", err, j.calls)
	}
	spent.InputTokens, spent.OutputTokens = 800, 0
	if err := f.db.AddJudgeUsage(f.ctx, spent); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := nextJudgeSelection(f, a); err != nil || j.calls != 1 {
			t.Fatalf("November cap sent: %v calls=%d", err, j.calls)
		}
	}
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

func (s *judgeServer) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.requests }

func TestJudgeStopsAfterUnauthorized(t *testing.T) {
	// Sequential: Selections share the 401 stop state and response sequence; a new engine must clear it.
	t.Parallel()
	f, _ := relevantFixture(t)
	server := &judgeServer{statuses: []int{429, 529, 200, 401}}
	h := httptest.NewServer(server)
	defer h.Close()
	f.deps.Judge = codex.Judge{Model: "jev-test", Key: "secret-judge-key", URL: h.URL, HTTP: h.Client()}
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: h.URL}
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
	// A new engine child judges again.
	f.e = New(f.deps)
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 5 || a.packet.RelevantFiles == "" {
		t.Fatalf("new engine did not judge: %v requests=%d", err, server.count())
	}
	checkJudgeStateReset(t, f)
}

// checkJudgeStateReset starts a new child's Run over a 401 left in run.state:
// the key is dropped and the parent's keys stay.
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
	if err != nil || rows["t1"] != (store.JudgeTotal{Requests: 4, InputTokens: 70}) {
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
	err = db.QueryRowContext(f.ctx, `SELECT COUNT(*),SUM(run_id=? AND purpose='relevant_files' AND model='jev-test'),group_concat(error,'|') FROM judge_usage`, a.runID).Scan(&count, &runs, &errorsText)
	if err != nil || count != 4 || runs != 4 || !strings.Contains(errorsText, "HTTP 401") || strings.Contains(errorsText, "secret-judge-key") {
		t.Fatalf("rows=%d prepare rows=%d errors=%q %v", count, runs, errorsText, err)
	}
}
