package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const analysisPath = "/api/usage?mode=analysis&from=2026-01-01T00:00:00Z&to=2026-01-04T00:00:00Z"
const analysisAt = "2026-01-02T03:04:05Z"

type analysisMetric struct {
	Recorded, Confirmed int64
	ConfirmedN          int64 `json:"confirmed_n"`
	MissingN            int64 `json:"missing_n"`
}

type analysisTotal struct {
	Key        *string
	Tokens     map[string]analysisMetric
	Hit, Reuse *float64
	Coverage   struct {
		Total  int64
		HitN   int64 `json:"hit_n"`
		ReuseN int64 `json:"reuse_n"`
	}
}

type analysisPage struct {
	Available, Partial bool
	HomeAvailable      bool       `json:"home_available"`
	CollectedSince     *time.Time `json:"collected_since"`
	Total              *analysisTotal
	Coverage           json.RawMessage
	Rows, Series       []analysisTotal
	Tasks              map[string]store.TaskTitle
	Goals              map[string]store.GoalTitle
	Filters            map[string][]*string
	Facets             map[string][]struct {
		Value *string
		Count int64
	}
	Sources []struct {
		ID, Error string
		AsOf      time.Time `json:"as_of"`
	}
	Relations    []usageQuotaRelation
	Quotas       []store.Quota
	Observations []store.QuotaObservation
	Errors       []struct{ Source, Error string }
}

func TestUsageAnalysis(t *testing.T) {
	t.Run("sources_filters_coverage_read_only", checkAnalysisSources)
	t.Run("zero_and_missing", checkAnalysisAvailability)
	t.Run("ordinal_facets_round_trip", checkAnalysisOrdinals)
	t.Run("read_failures", checkAnalysisFailures)
	t.Run("task_titles", checkAnalysisTaskTitles)
	t.Run("home_history_states", checkAnalysisHome)
	t.Run("append_snapshot", func(t *testing.T) { checkAnalysisOverlap(t, false) })
	t.Run("cancel_during_read", func(t *testing.T) { checkAnalysisOverlap(t, true) })
}

func analysisFixture(t *testing.T) (string, string, string, *store.Store, *store.Store) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a, Prefix: "A"}, {Path: b, Prefix: "B"}})
	for _, s := range []*store.Store{sa, sb} {
		seedTask(t, s)
	}
	analysisEvent(t, sa, "codex-auth", 100, 50, true)
	analysisEvent(t, sa, "codex-auth-2", 300, 30, false)
	analysisEvent(t, sb, "codex-auth", 1000, 800, true)
	return home, a, b, sa, sb
}

func analysisEvent(t *testing.T, s *store.Store, account string, input, cached int, known bool) {
	run := seedRun(t, s, "implement", 1)
	usage := consoleRow{"Input": input, "CachedInput": cached, "Output": 10}
	cache := consoleRow{"PrevInput": input}
	if known {
		usage["Known"] = consoleRow{"Input": true, "CachedInput": true, "Output": true}
		cache["PrevInputKnown"] = true
	}
	payload, err := json.Marshal(consoleRow{"Provider": "codex", "Model": "model", "Account": account, "Status": "completed", "Usage": usage, "Cache": cache, "Items": []string{"private-prompt-value"}, "Error": "private-error-token"})
	compareEqual(t, err, nil)
	at, err := time.Parse(time.RFC3339, analysisAt)
	compareEqual(t, err, nil)
	compareEqual(t, s.AppendEvent(contractContext(t), run, "model_response", string(payload), at), nil)
}

func analysisRead(t *testing.T, s *store.Store, project, path string) analysisPage {
	out := consoleGetRequest(uiHandler(s, project, "127.0.0.1:1234", "127.0.0.1:1"), path)
	if out.Code != 200 {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
	for _, secret := range []string{"private-prompt-value", "private-error-token", "private-auth-value", "Items", "AccessToken"} {
		if strings.Contains(out.Body.String(), secret) {
			t.Fatalf("analysis exposed %s", secret)
		}
	}
	var page analysisPage
	compareEqual(t, json.Unmarshal(out.Body.Bytes(), &page), nil)
	return page
}

func checkAnalysisSources(t *testing.T) {
	home, a, b, sa, sb := analysisFixture(t)
	writeTestFile(t, filepath.Join(home, ".theora", "config", "codex-auth.json"), `{"AccessToken":"private-auth-value"}`)
	path := filepath.Join(home, ".theora", "data", "core.sqlite3")
	hs, err := store.Open(path)
	compareEqual(t, err, nil)
	defer hs.Close()
	at, _ := time.Parse(time.RFC3339, analysisAt)
	// One judge call is one usage row, so each project's call count is the number of rows it wrote.
	for project, calls := range map[*store.Store]int{sa: 7, sb: 99} {
		for range calls {
			compareEqual(t, project.AddJudgeCall(contractContext(t), store.JudgeCall{At: at, Purpose: "curator", Provider: "typesafe", Model: "jev", Input: 10}), nil)
		}
	}
	for _, account := range []string{"codex-auth", "codex-auth-2"} {
		compareEqual(t, hs.SaveQuota(contractContext(t), account, store.Quota{Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: 25, ResetsAt: at.Add(time.Hour)}}}, at), nil)
	}
	before := []any{analysisFiles(t, home), analysisFiles(t, a), analysisFiles(t, b)}
	page := analysisRead(t, sa, a, analysisPath+"&by=task")
	compareEqual(t, []any{page.Available, page.Partial, page.HomeAvailable, len(page.Sources), len(page.Rows), len(page.Series), len(page.Quotas), len(page.Observations)}, []any{true, false, true, 2, 2, 1, 2, 2})
	compareEqual(t, page.CollectedSince.Equal(at), true)
	compareEqual(t, page.Total.Tokens["input"], analysisMetric{Recorded: 1100, Confirmed: 1100, ConfirmedN: 2, MissingN: 1})
	compareEqual(t, []int64{page.Total.Coverage.Total, page.Total.Coverage.HitN, page.Total.Coverage.ReuseN}, []int64{3, 2, 2})
	if math.Abs(*page.Total.Hit-850.0/1100) > 1e-12 || math.Abs(*page.Total.Reuse-.65) > 1e-12 {
		t.Fatal("ratios did not merge sums/counts", page.Total)
	}
	for _, source := range page.Sources {
		if source.AsOf.IsZero() || source.Error != "" {
			t.Fatal("missing source snapshot", source)
		}
	}
	checkAnalysisFilters(t, sa, a, page.Sources[0].ID)
	future := analysisRead(t, sa, a, "/api/usage?mode=analysis&from=2027-01-01T00:00:00Z&to=2027-01-02T00:00:00Z&account=gone")
	compareEqual(t, future.Quotas, page.Quotas)
	compareEqual(t, []any{len(future.Observations), future.CollectedSince.Equal(at), future.Total.Coverage.Total}, []any{0, true, int64(0)})
	compareEqual(t, []any{analysisFiles(t, home), analysisFiles(t, a), analysisFiles(t, b)}, before)
	for _, query := range []string{"mode=", "mode=other", "mode=analysis&by=other", "mode=analysis&mode=analysis", "mode=analysis;by=task", "mode=analysis&unknown=x"} {
		out := consoleGetRequest(uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1"), "/api/usage?"+query)
		compareEqual(t, out.Code, 400)
	}
	compareEqual(t, consoleGetRequest(uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1"), "/api/usage").Code, 400)
}

func checkAnalysisFilters(t *testing.T, s *store.Store, project, id string) {
	for _, tc := range []struct {
		query       string
		count, rows int64
	}{
		{"&task=" + id + "/g/t", 2, 1},
		{"&account=codex-auth&account=codex-auth-2", 3, 2},
		{"&project=" + id + "&account=codex-auth-2", 1, 1},
		{"&account=gone", 0, 0},
		{"&project=" + strings.Repeat("f", 64), 0, 0},
	} {
		page := analysisRead(t, s, project, analysisPath+"&by=task"+tc.query)
		compareEqual(t, []any{tc.query, page.Available, page.Total.Coverage.Total, int64(len(page.Rows))}, []any{tc.query, true, tc.count, tc.rows})
		if tc.count == 0 && (page.Total.Hit != nil || page.Total.Reuse != nil || len(page.Filters) == 0) {
			t.Fatal("empty selection lost", page)
		}
	}
	page := analysisRead(t, s, project, analysisPath+"&project="+id)
	compareEqual(t, len(page.Facets["project"]), 2)
	page = analysisRead(t, s, project, analysisPath+"&account=codex-auth-2")
	compareEqual(t, []any{page.Total.Hit, page.Total.Reuse, page.Total.Tokens["input"].Recorded, page.Total.Tokens["input"].MissingN}, []any{(*float64)(nil), (*float64)(nil), int64(0), int64(1)})
}

// WAL bytes carry persistent commits; only the reader coordination SHM is excluded.
func analysisFiles(t *testing.T, root string) map[string][32]byte {
	files := map[string][32]byte{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasSuffix(path, "-shm") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = sha256.Sum256(data)
		return nil
	})
	compareEqual(t, err, nil)
	return files
}

func checkAnalysisTaskTitles(t *testing.T) {
	_, a, _, sa, sb := analysisFixture(t)
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	transitionTask(t, sa, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, sa, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	compareEqual(t, sa.AddGoal(t.Context(), graph.Goal{ID: "unused", Title: "unused", Spec: "spec"}, []graph.Task{
		{GoalID: "unused", ID: "t", Title: "unused task", Spec: "spec", Status: graph.ReadyStatus},
	}, nil), nil)
	used, err := sa.Task(t.Context(), ref)
	compareEqual(t, err, nil)
	other, err := sb.Task(t.Context(), ref)
	compareEqual(t, err, nil)
	unused, err := sa.Task(t.Context(), graph.TaskRef{GoalID: "unused", ID: "t"})
	compareEqual(t, err, nil)
	usedGoal, err := sa.Goal(t.Context(), "g")
	compareEqual(t, err, nil)
	otherGoal, err := sb.Goal(t.Context(), "g")
	compareEqual(t, err, nil)
	unusedGoal, err := sa.Goal(t.Context(), "unused")
	compareEqual(t, err, nil)
	for _, query := range []string{"", "&by=task", "&by=goal"} {
		page := analysisRead(t, sa, a, analysisPath+query)
		id := page.Sources[0].ID
		want := map[string]store.TaskTitle{
			page.Sources[0].ID + "/g/t": {Seq: used.Seq, Title: "task"},
			page.Sources[1].ID + "/g/t": {Seq: other.Seq, Title: "task"},
		}
		compareEqual(t, page.Tasks, want)
		compareEqual(t, page.Goals, map[string]store.GoalTitle{
			page.Sources[0].ID + "/g": {Seq: usedGoal.Seq, Title: "goal"},
			page.Sources[1].ID + "/g": {Seq: otherGoal.Seq, Title: "goal"},
		})
		// A selected Task keeps its label even when the current time range has no usage.
		path := strings.Replace(analysisPath, "from=2026-01-01", "from=2026-01-03", 1)
		page = analysisRead(t, sa, a, path+"&task="+id+"/unused/t")
		compareEqual(t, page.Tasks, map[string]store.TaskTitle{id + "/unused/t": {Seq: unused.Seq, Title: "unused task"}})
		compareEqual(t, page.Goals, map[string]store.GoalTitle{id + "/unused": {Seq: unusedGoal.Seq, Title: "unused"}})
		compareEqual(t, page.Total.Coverage.Total, int64(0))
		page = analysisRead(t, sa, a, path+query+"&goal="+id+"/unused&goal="+id+"/missing")
		compareEqual(t, page.Goals, map[string]store.GoalTitle{id + "/unused": {Seq: unusedGoal.Seq, Title: "unused"}})
		compareEqual(t, len(page.Tasks), 0)
	}
}

func checkAnalysisAvailability(t *testing.T) {
	_, a, _, sa, _ := analysisFixture(t)
	analysisEvent(t, sa, "availability", 100, 0, true)
	run := seedRun(t, sa, "implement", 1)
	at, _ := time.Parse(time.RFC3339, analysisAt)
	payload := `{"Provider":"codex","Account":"availability","Usage":{"Input":100,"Output":10,"Known":{"Input":true,"Output":true}},"Cache":{"PrevInput":100,"PrevInputKnown":true}}`
	compareEqual(t, sa.AppendEvent(contractContext(t), run, "model_response", payload, at), nil)
	page := analysisRead(t, sa, a, analysisPath+"&account=availability")
	compareEqual(t, []int64{page.Total.Coverage.Total, page.Total.Coverage.HitN, page.Total.Coverage.ReuseN}, []int64{2, 1, 1})
	compareEqual(t, page.Total.Tokens["cached"], analysisMetric{ConfirmedN: 1, MissingN: 1})
	if page.Total.Hit == nil || *page.Total.Hit != 0 || page.Total.Reuse == nil || *page.Total.Reuse != 0 {
		t.Fatal("explicit zero and missing cached value were conflated", page.Total)
	}
}

func checkAnalysisOrdinals(t *testing.T) {
	project, s := analysisOrdinalFixture(t)
	page := analysisRead(t, s, project, analysisPath)
	compareEqual(t, page.Total.Coverage.Total, int64(5))
	want := map[string]map[string][2]int64{
		"attempt": {"null": {4, 120}, "2": {1, 30}},
		"round":   {"null": {2, 70}, "1": {1, 30}, "3": {2, 50}},
	}
	for _, key := range []string{"attempt", "round"} {
		compareEqual(t, len(page.Facets[key]), len(want[key]))
		for _, facet := range page.Facets[key] {
			value := analysisOrdinalChoice(t, facet.Value)
			expected, ok := want[key][value]
			if !ok {
				t.Fatalf("unexpected %s facet %q", key, value)
			}
			compareEqual(t, facet.Count, expected[0])
			selected := analysisRead(t, s, project, analysisPath+"&"+url.Values{key: {value}}.Encode())
			compareEqual(t, [2]int64{selected.Total.Coverage.Total, selected.Total.Tokens["input"].Recorded}, expected)
		}
	}
	cross := map[string][2]int64{"null/null": {2, 70}, "null/3": {2, 50}, "2/1": {1, 30}}
	for _, attempt := range page.Facets["attempt"] {
		for _, round := range page.Facets["round"] {
			a, r := analysisOrdinalChoice(t, attempt.Value), analysisOrdinalChoice(t, round.Value)
			query := url.Values{"attempt": {a}, "round": {r}}
			selected := analysisRead(t, s, project, analysisPath+"&"+query.Encode())
			compareEqual(t, [2]int64{selected.Total.Coverage.Total, selected.Total.Tokens["input"].Recorded}, cross[a+"/"+r])
		}
	}
}

func analysisOrdinalChoice(t *testing.T, value *string) string {
	if value == nil {
		return "null"
	}
	n, err := strconv.Atoi(*value)
	if err != nil || n <= 0 {
		t.Fatalf("ordinal facet must be null or positive, got %q", *value)
	}
	return *value
}

func analysisOrdinalFixture(t *testing.T) (string, *store.Store) {
	home := projectHome(t)
	project, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: project}})
	ref := seedTask(t, s)
	ctx := contractContext(t)
	at, err := time.Parse(time.RFC3339, analysisAt)
	compareEqual(t, err, nil)
	runs := []store.Run{
		{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "design", Attempt: 0, Round: 3, StartedAt: at},
		{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "retro", Attempt: 0, Round: 0, StartedAt: at},
		{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "implement", Attempt: 2, Round: 1, StartedAt: at},
		{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "review", Attempt: 9, Round: 9, StartedAt: at},
	}
	for i := range runs {
		if i == 3 {
			runs[i].ParentRun = runs[0].ID
		}
		runs[i].ID, err = s.StartRun(ctx, runs[i])
		compareEqual(t, err, nil)
		payload, err := json.Marshal(consoleRow{"Provider": "codex", "Usage": consoleRow{"Input": (i + 1) * 10, "Known": consoleRow{"Input": true}}})
		compareEqual(t, err, nil)
		compareEqual(t, s.AppendEvent(ctx, runs[i].ID, "model_response", string(payload), at), nil)
	}
	compareEqual(t, s.AddGoal(ctx, graph.Goal{ID: "h", Title: "review", Spec: "review"}, []graph.Task{{GoalID: "h", ID: "goal-review", Title: "review", Spec: "review", Status: graph.ReadyStatus, Touches: []string{"a.go"}}}, nil), nil)
	_, err = s.SelectExecution(ctx, store.ExecutionRequest{Scope: "goal", Action: "start", Target: "h"})
	compareEqual(t, err, nil)
	id, _, err := s.StartGoalReviewRun(ctx, "h", "goal-review", store.DesignHash(""), at)
	compareEqual(t, err, nil)
	if id == 0 {
		t.Fatal("Goal review did not start")
	}
	compareEqual(t, s.AppendEvent(ctx, id, "model_response", `{"Provider":"codex","Usage":{"Input":50,"Known":{"Input":true}}}`, at), nil)
	stored, err := s.Runs(ctx, ref, nil)
	compareEqual(t, err, nil)
	compareEqual(t, len(stored), len(runs))
	for i, run := range stored {
		compareEqual(t, []any{run.ID, run.Attempt, run.Round, run.ParentRun}, []any{runs[i].ID, runs[i].Attempt, runs[i].Round, runs[i].ParentRun})
	}
	stored, err = s.Runs(ctx, graph.TaskRef{GoalID: "h", ID: "goal-review"}, nil)
	compareEqual(t, err, nil)
	compareEqual(t, len(stored), 1)
	compareEqual(t, []int{stored[0].Attempt, stored[0].Round}, []int{0, 0})
	return project, s
}

func checkAnalysisFailures(t *testing.T) {
	home, a, b, sa, _ := analysisFixture(t)
	broken := filepath.Join(t.TempDir(), "missing-project")
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}, {Path: broken}})
	page := analysisRead(t, sa, a, analysisPath)
	compareEqual(t, []any{page.Partial, page.Available, page.Total.Coverage.Total, len(page.Errors)}, []any{true, true, int64(3), 1})
	// A schema the read-only boundary cannot accept stays unchanged and excluded.
	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	defer db.Close()
	_, err = db.Exec("ALTER TABLE usage RENAME COLUMN input TO old_input")
	compareEqual(t, err, nil)
	before := analysisFiles(t, b)
	page = analysisRead(t, sa, a, analysisPath)
	compareEqual(t, []any{page.Partial, page.Total.Coverage.Total, len(page.Errors)}, []any{true, int64(2), 2})
	compareEqual(t, analysisFiles(t, b), before)
	id := page.Sources[1].ID
	used, err := sa.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	compareEqual(t, err, nil)
	compareEqual(t, page.Tasks, map[string]store.TaskTitle{page.Sources[0].ID + "/g/t": {Seq: used.Seq, Title: "task"}})
	goal, err := sa.Goal(t.Context(), "g")
	compareEqual(t, err, nil)
	compareEqual(t, page.Goals, map[string]store.GoalTitle{page.Sources[0].ID + "/g": {Seq: goal.Seq, Title: "goal"}})
	for _, query := range []string{"&project=" + id, "&goal=" + id + "/g", "&task=" + id + "/g/t"} {
		page = analysisRead(t, sa, a, analysisPath+query)
		compareEqual(t, []any{page.Available, page.Total, string(page.Coverage)}, []any{false, (*analysisTotal)(nil), "null"})
		_, failedTitle := page.Goals[id+"/g"]
		compareEqual(t, failedTitle, false)
	}
	missing := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: broken}})
	page = analysisRead(t, sa, missing, analysisPath)
	compareEqual(t, []any{page.Available, page.Total, len(page.Errors)}, []any{false, (*analysisTotal)(nil), 2})
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid registry with private-auth-value")
	page = analysisRead(t, sa, a, analysisPath)
	compareEqual(t, []any{page.Partial, page.Total.Coverage.Total, len(page.Errors)}, []any{true, int64(2), 1})
	page = analysisRead(t, sa, a, analysisPath+"&project="+id)
	compareEqual(t, []any{page.Available, page.Total}, []any{false, (*analysisTotal)(nil)})
}

func checkAnalysisHome(t *testing.T) {
	for _, state := range []string{"absent", "broken", "query_error"} {
		t.Run(state, func(t *testing.T) {
			home, a, _, sa, _ := analysisFixture(t)
			path := filepath.Join(home, ".theora", "data", "core.sqlite3")
			if state != "absent" {
				hs, err := store.Open(path)
				compareEqual(t, err, nil)
				compareEqual(t, hs.Close(), nil)
				if state == "broken" {
					writeTestFile(t, path, "not a database")
				} else {
					db, err := sql.Open("sqlite", path)
					compareEqual(t, err, nil)
					defer db.Close()
					_, err = db.Exec("DROP TABLE quotas")
					compareEqual(t, err, nil)
					compareEqual(t, db.Close(), nil)
				}
			}
			before := analysisFiles(t, home)
			page := analysisRead(t, sa, a, analysisPath)
			bad := state == "broken" || state == "query_error"
			compareEqual(t, []any{page.HomeAvailable, page.Partial, page.Total.Coverage.Total}, []any{!bad, bad, int64(3)})
			if bad && (len(page.Errors) != 1 || page.Errors[0].Source != "home") {
				t.Fatal(page.Errors)
			}
			// Read-only SQLite may create empty WAL sidecars for an existing WAL DB.
			after := analysisFiles(t, home)
			for path := range after {
				if strings.HasSuffix(path, "-wal") && before[path] == ([32]byte{}) {
					delete(after, path)
				}
			}
			compareEqual(t, after, before)
		})
	}
}

func checkAnalysisOverlap(t *testing.T, cancelRead bool) {
	_, a, _, sa, _ := analysisFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	path := filepath.Join(a, ".theora", "data", "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	compareEqual(t, err, nil)
	defer db.Close()
	// The writer connection must open after the barrier registers its function and before
	// the held runs view exists, so its own statements still resolve.
	armed, entered, release := historyBarrierScope(t, ctx, path)
	writer, err := store.Open(path)
	compareEqual(t, err, nil)
	defer writer.Close()
	run := seedRun(t, writer, "implement", 1)
	installHistoryRunsView(t, ctx, db, historyBarrierName(path))
	armed <- struct{}{}
	handler := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		out := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://localhost:1234"+analysisPath, nil).WithContext(ctx)
		handler.ServeHTTP(out, r)
		result <- out
	}()
	joined := false
	defer func() {
		cancel()
		if !joined {
			awaitSignal(t, result)
		}
	}()
	select {
	case <-entered:
	case out := <-result:
		joined = true
		t.Fatalf("analysis did not reach read barrier: %d %s", out.Code, out.Body)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if cancelRead {
		cancel()
	} else {
		at, _ := time.Parse(time.RFC3339, analysisAt)
		payload := `{"Provider":"codex","Account":"new-account","Model":"new-model","Usage":{"Input":500,"CachedInput":250,"Output":10,"Known":{"Input":true,"CachedInput":true,"Output":true}},"Cache":{"PrevInput":500,"PrevInputKnown":true}}`
		compareEqual(t, writer.AppendEvent(ctx, run, "model_response", payload, at), nil)
		close(release)
	}
	out := awaitSignal(t, result)
	joined = true
	if cancelRead {
		if out.Code == 200 || !strings.Contains(out.Body.String(), context.Canceled.Error()) {
			t.Fatal("analysis did not propagate cancellation", out.Code, out.Body)
		}
		return
	}
	compareEqual(t, out.Code, 200)
	var page analysisPage
	compareEqual(t, json.Unmarshal(out.Body.Bytes(), &page), nil)
	compareEqual(t, page.Total.Coverage.Total, int64(3))
	var rows, series, accounts int64
	for _, row := range page.Rows {
		rows += row.Coverage.Total
	}
	for _, row := range page.Series {
		series += row.Coverage.Total
	}
	for _, row := range page.Facets["account"] {
		accounts += row.Count
	}
	compareEqual(t, []int64{rows, series, accounts}, []int64{3, 3, 3})
	after := analysisRead(t, sa, a, analysisPath)
	compareEqual(t, after.Total.Coverage.Total, int64(4))
}

func checkQuotaHTTP(t *testing.T) {
	home, a, b, sa, _ := analysisFixture(t)
	hs, err := store.Open(filepath.Join(home, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	defer hs.Close()
	at, _ := time.Parse(time.RFC3339, analysisAt)
	for n, used := range []float64{20, 30} {
		observed := at.Add(-time.Minute)
		if n == 1 {
			observed = at.Add(time.Minute)
		}
		compareEqual(t, hs.SaveQuota(contractContext(t), "codex-auth", store.Quota{Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: used, ResetsAt: at.Add(3 * time.Hour)}}}, observed), nil)
	}
	path := analysisPath + "&window_account=codex-auth&window_label=5h"
	page := analysisRead(t, sa, a, path)
	compareEqual(t, len(page.Relations), 1)
	r := page.Relations[0]
	compareEqual(t, []any{r.Delta, r.Tokens, r.Count, r.Ratio, r.Intervals[0].Reason}, []any{10.0, int64(1120), 1, new(10.0 / 1120), ""})
	id := page.Sources[0].ID
	narrow := analysisRead(t, sa, a, path+"&task="+id+"/g/t&model=model&account=codex-auth")
	r = narrow.Relations[0]
	compareEqual(t, []any{r.Delta, r.Tokens, r.Ratio, *r.Intervals[0].Delta}, []any{10.0, int64(110), new(10.0 / 110), 10.0})
	// The first observation is context, not a prorated period delta.
	overlap := strings.Replace(path, "from=2026-01-01T00:00:00Z", "from="+analysisAt, 1)
	r = analysisRead(t, sa, a, overlap).Relations[0]
	compareEqual(t, []any{r.Intervals[0].Reason, r.Intervals[0].Delta, r.Ratio}, []any{"partial_period", (*float64)(nil), (*float64)(nil)})
	analysisEvent(t, sa, "codex-auth", 50, 10, false)
	r = analysisRead(t, sa, a, path).Relations[0]
	compareEqual(t, []any{r.Intervals[0].Reason, *r.Intervals[0].Delta, r.Ratio}, []any{"tokens_unconfirmed", 10.0, (*float64)(nil)})
	compareEqual(t, r.Intervals[0].Coverage["total"], float64(3))
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a}, {Path: b}, {Path: filepath.Join(t.TempDir(), "missing")}})
	r = analysisRead(t, sa, a, path).Relations[0]
	compareEqual(t, []any{r.Intervals[0].Reason, *r.Intervals[0].Delta, r.Ratio}, []any{"partial_sources", 10.0, (*float64)(nil)})
	// An unrelated failed source must not spoil a fully selected source scope.
	empty := analysisRead(t, sa, a, path+"&project="+id+"&account=gone")
	compareEqual(t, []any{empty.Partial, empty.Relations[0].Intervals[0].Reason, *empty.Relations[0].Intervals[0].Delta}, []any{true, "zero_tokens", 10.0})
}
