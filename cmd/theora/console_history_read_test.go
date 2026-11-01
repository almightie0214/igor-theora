package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"modernc.org/sqlite"
)

const (
	historyA = "2026-01-01T01:00:00Z"
	historyB = "2026-01-02T02:00:00Z"
	historyC = "2026-01-03T03:00:00Z"
)

type historyPage struct {
	Rows, Groups []consoleRow
	Total        int
	Partial      bool
}

func checkHistoryCompletionRead(t *testing.T) {
	for _, last := range []string{"only", "goal-review"} {
		t.Run(last, func(t *testing.T) { checkHistoryCompletionOverlap(t, last) })
	}
}

func historyTransition(t *testing.T, ctx context.Context, s *store.Store, goal, id string, event graph.Event, at string) {
	ref := graph.TaskRef{GoalID: goal, ID: id}
	task, err := s.Task(ctx, ref)
	compareEqual(t, err, nil)
	tr, err := graph.Next(task, event)
	compareEqual(t, err, nil)
	when, err := time.Parse(time.RFC3339, at)
	compareEqual(t, err, nil)
	compareEqual(t, s.ApplyTransition(ctx, ref, tr, when), nil)
}

func seedHistoryLast(t *testing.T, ctx context.Context, s *store.Store, last string) int {
	tasks := []graph.Task{{GoalID: "g", ID: "only", Title: "visible-work", Status: graph.ReadyStatus}}
	if last == "goal-review" {
		tasks = append(tasks, graph.Task{GoalID: "g", ID: "second", Title: "visible-work", Status: graph.ReadyStatus})
	}
	compareEqual(t, s.AddGoal(ctx, graph.Goal{ID: "g", Title: "History"}, tasks, nil), nil)
	if last == "goal-review" {
		at, _ := time.Parse(time.RFC3339, historyB)
		finishProjectTask(t, s, "g", "only", at)
		finishProjectTask(t, s, "g", "second", at)
		historyTransition(t, ctx, s, "g", last, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true}, historyA)
	}
	historyTransition(t, ctx, s, "g", last, graph.Event{Kind: graph.AttemptStarted}, historyA)
	at, _ := time.Parse(time.RFC3339, historyA)
	_, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: last, Attempt: 1, Stage: "implement", StartedAt: at})
	compareEqual(t, err, nil)
	if last == "only" {
		return 1
	}
	return 3
}

// The VIEW delays only a test-owned runs read; each request still opens its real read-only Store.
func historyReadBarrier(t *testing.T, ctx context.Context, db *sql.DB, path string) (chan<- struct{}, <-chan struct{}, chan<- struct{}) {
	armed, entered, release := historyBarrierScope(t, ctx, path)
	installHistoryRunsView(t, ctx, db, historyBarrierName(path))
	return armed, entered, release
}

func historyBarrierName(path string) string {
	return fmt.Sprintf("history_read_%x", sha256.Sum256([]byte(path)))
}

// A connection resolves the function when it prepares a statement, so a caller that
// writes while a read is held registers first and opens its writer afterwards.
func historyBarrierScope(t *testing.T, ctx context.Context, path string) (chan<- struct{}, <-chan struct{}, chan<- struct{}) {
	armed, entered, release := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{})
	err := sqlite.RegisterScalarFunction(historyBarrierName(path), 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		select {
		case <-armed:
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
		}
		return int64(1), nil
	})
	compareEqual(t, err, nil)
	return armed, entered, release
}

func installHistoryRunsView(t *testing.T, ctx context.Context, db *sql.DB, name string) {
	// The read barrier replaces runs, so remove the unrelated input writer dependency first.
	_, err := db.ExecContext(ctx, "DROP TRIGGER task_inputs_add; ALTER TABLE runs RENAME TO history_runs")
	compareEqual(t, err, nil)
	_, err = db.ExecContext(ctx, "CREATE VIEW runs AS SELECT * FROM history_runs WHERE "+name+"()=1")
	compareEqual(t, err, nil)
}

func checkHistoryCompletionOverlap(t *testing.T, last string) {
	testHome(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	project, s := projectStore(t)
	writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: project}})
	total := seedHistoryLast(t, ctx, s, last)
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	writer, err := store.Open(path)
	compareEqual(t, err, nil)
	defer writer.Close()
	db, err := sql.Open("sqlite", path)
	compareEqual(t, err, nil)
	defer db.Close()
	var mode string
	compareEqual(t, db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode), nil)
	compareEqual(t, mode, "wal")
	var priority int
	compareEqual(t, db.QueryRowContext(ctx, "SELECT priority FROM goals WHERE id='g'").Scan(&priority), nil)
	compareEqual(t, priority, 0)
	before, err := writer.ExecutionControl(ctx)
	compareEqual(t, err, nil)
	armed, entered, release := historyReadBarrier(t, ctx, db, path)
	checkHistoryBefore(t, s, project, last, total)
	armed <- struct{}{}
	result := make(chan *httptest.ResponseRecorder, 1)
	handler := uiHandler(s, project, "127.0.0.1:1234", "127.0.0.1:1")
	go func() {
		r := httptest.NewRequest("GET", "http://localhost:1234/api/project-done", nil).WithContext(ctx)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		result <- out
	}()
	joined := false
	defer func() {
		cancel()
		if !joined {
			<-result
		}
	}()
	select {
	case <-entered:
	case out := <-result:
		joined = true
		t.Fatalf("query did not reach runs barrier: %d %s", out.Code, out.Body)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	historyTransition(t, ctx, writer, "g", last, graph.Event{Kind: graph.AttemptMerged, Commit: "last-commit"}, historyC)
	checkHistoryStored(t, ctx, db, last)
	after, err := writer.ExecutionControl(ctx)
	compareEqual(t, err, nil)
	compareEqual(t, after, before)
	close(release)
	select {
	case out := <-result:
		joined = true
		compareEqual(t, out.Code, 200)
		var page historyPage
		decodeProjectJSON(t, out.Body.String(), &page)
		checkHistoryOverlapPage(t, page, last, total)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	read, err := store.OpenReadOnly(path)
	compareEqual(t, err, nil)
	defer read.Close()
	checkHistoryAfter(t, read, project, last, total)
}

func checkHistoryStored(t *testing.T, ctx context.Context, db *sql.DB, last string) {
	var status, at, commit string
	compareEqual(t, db.QueryRowContext(ctx, "SELECT status,updated_at,merged_commit FROM tasks WHERE goal_id='g' AND id=?", last).Scan(&status, &at, &commit), nil)
	compareEqual(t, []string{status, at, commit}, []string{"done", historyC, "last-commit"})
}

func checkHistoryBefore(t *testing.T, s *store.Store, project, last string, total int) {
	var board consoleProjectData
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-board"), &board)
	found := false
	for _, row := range board.GoalTasks {
		if row["id"] == last {
			found = true
			compareEqual(t, []any{row["status"], row["updated_at"]}, []any{"running", historyA})
		}
	}
	compareEqual(t, found, true)
	var page historyPage
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done"), &page)
	if total == 1 {
		compareEqual(t, page.Total, 0)
		return
	}
	compareEqual(t, len(page.Groups), 1)
	g := page.Groups[0]
	compareEqual(t, []any{g["goal_done"], g["goal_total"], g["completed_at"], g["activity_at"]}, []any{float64(total - 1), float64(total), "", historyB})
	compareEqual(t, g["goal_status"], "open")
}

func checkHistoryOverlapPage(t *testing.T, page historyPage, last string, total int) {
	compareEqual(t, page.Partial, false)
	if len(page.Groups) == 0 && total == 1 {
		return
	}
	compareEqual(t, len(page.Groups), 1)
	g := page.Groups[0]
	if g["goal_status"] != "done" {
		compareEqual(t, g["goal_status"], "open")
		compareEqual(t, []any{g["goal_done"], g["goal_total"], g["completed_at"], g["activity_at"]}, []any{float64(total - 1), float64(total), "", historyB})
		for _, raw := range g["rows"].([]any) {
			if raw.(map[string]any)["id"] == last {
				t.Fatal("running Task entered done history", raw)
			}
		}
		return
	}
	checkHistoryCompleted(t, g, total)
	checkHistoryChild(t, g["rows"].([]any), last)
}

func checkHistoryCompleted(t *testing.T, g consoleRow, total int) {
	compareEqual(t, []any{g["goal_status"], g["goal_done"], g["goal_total"], g["completed_at"], g["activity_at"]}, []any{"done", float64(total), float64(total), historyC, historyC})
}

func checkHistoryChild(t *testing.T, rows []any, last string) {
	found := false
	for _, raw := range rows {
		row := raw.(map[string]any)
		want := historyB
		if row["id"] == last {
			found, want = true, historyC
		}
		compareEqual(t, []any{row["status"], row["updated_at"]}, []any{"done", want})
	}
	compareEqual(t, found, true)
}

func checkHistoryAfter(t *testing.T, s *store.Store, project, last string, total int) {
	var page historyPage
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done"), &page)
	compareEqual(t, len(page.Groups), 1)
	checkHistoryCompleted(t, page.Groups[0], total)
	compareEqual(t, len(page.Groups[0]["rows"].([]any)), total)
	checkHistoryChild(t, page.Groups[0]["rows"].([]any), last)
	for _, route := range []string{"/api/project-done?view=tasks", "/api/done"} {
		decodeProjectJSON(t, consoleGet(t, s, project, route), &page)
		rows := make([]any, 0, len(page.Rows))
		for _, row := range page.Rows {
			rows = append(rows, map[string]any(row))
		}
		checkHistoryChild(t, rows, last)
	}
	if total > 1 {
		decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done?q=visible-work"), &page)
		compareEqual(t, len(page.Groups), 1)
		checkHistoryCompleted(t, page.Groups[0], total)
		compareEqual(t, page.Groups[0]["count"], float64(total-1))
	}
}

func checkHistoryCompletionSummary(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: a}, {Path: b}})
	tasks := []graph.Task{{GoalID: "g", ID: "keep", Title: "keep-visible", Status: graph.ReadyStatus}, {GoalID: "g", ID: "hidden", Title: "later-hidden", Status: graph.ReadyStatus}}
	compareEqual(t, sa.AddGoal(ctx, graph.Goal{ID: "g", Title: "History"}, tasks, nil), nil)
	atB, _ := time.Parse(time.RFC3339, historyB)
	atC, _ := time.Parse(time.RFC3339, historyC)
	finishProjectTask(t, sa, "g", "keep", atB)
	finishProjectTask(t, sa, "g", "hidden", atC)
	compareEqual(t, sb.AddGoal(ctx, graph.Goal{ID: "g", Title: "Other"}, []graph.Task{{GoalID: "g", ID: "keep", Title: "keep-visible", Status: graph.ReadyStatus}}, nil), nil)
	finishProjectTask(t, sb, "g", "keep", atB)
	var page historyPage
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?sort=completed&dir=desc"), &page)
	compareEqual(t, len(page.Groups), 2)
	g, other := page.Groups[0], page.Groups[1]
	compareEqual(t, g["goal_title"], "History")
	compareEqual(t, []any{g["goal_done"], g["goal_total"], g["completed_at"], g["activity_at"]}, []any{float64(2), float64(3), "", historyC})
	compareEqual(t, []any{other["goal_status"], other["goal_done"], other["goal_total"], other["completed_at"], other["activity_at"]}, []any{"done", float64(1), float64(1), historyB, historyB})
	source := g["project"].(string)
	for _, query := range []string{"q=keep-visible", "goal=" + source + "/g", "q=keep-visible&goal=" + source + "/g"} {
		var filtered historyPage
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?sort=completed&dir=desc&"+query), &filtered)
		compareEqual(t, []any{query, filtered.Groups[0]["project"]}, []any{query, source})
		checkHistorySameSummary(t, g, filtered.Groups[0])
	}
	var ascending historyPage
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?q=keep-visible&sort=completed&dir=asc"), &ascending)
	compareEqual(t, ascending.Groups[0]["project"], other["project"])
	for _, order := range []string{"goal", "task", "attempt", "completed"} {
		var ordered historyPage
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?goal="+source+"/g&sort="+order+"&dir=asc"), &ordered)
		children := ordered.Groups[0]["rows"].([]any)
		compareEqual(t, []any{order, children[0].(map[string]any)["id"], children[1].(map[string]any)["id"]}, []any{order, "hidden", "keep"})
	}
	checkHistoryPageSummary(t, sa, a, source, g)
	_, err := sa.CloseGoal(ctx, "g", "unfinished final review", "human")
	compareEqual(t, err, nil)
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?goal="+source+"/g"), &page)
	closed := page.Groups[0]
	compareEqual(t, []any{closed["closed"], closed["goal_status"], closed["goal_done"], closed["goal_total"], closed["completed_at"], closed["activity_at"]}, []any{true, "closed", float64(2), float64(3), "", historyC})
	t.Run("MissingCompletionTime", checkHistoryMissingTime)
}

func checkHistorySameSummary(t *testing.T, a, b consoleRow) {
	for _, field := range []string{"goal_status", "goal_done", "goal_total", "completed_at", "activity_at"} {
		compareEqual(t, []any{field, b[field]}, []any{field, a[field]})
	}
}

func checkHistoryPageSummary(t *testing.T, s *store.Store, project, source string, want consoleRow) {
	ctx := contractContext(t)
	at, _ := time.Parse(time.RFC3339, historyA)
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("page-%02d", i)
		compareEqual(t, s.AddGoal(ctx, graph.Goal{ID: id, Title: "Page"}, []graph.Task{{GoalID: id, ID: "only", Title: "page-work", Status: graph.ReadyStatus}}, nil), nil)
		finishProjectTask(t, s, id, "only", at)
	}
	var page historyPage
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done?project="+source+"&sort=goal&dir=desc&page=2"), &page)
	compareEqual(t, []int{page.Total, len(page.Groups)}, []int{51, 1})
	compareEqual(t, page.Groups[0]["goal"], "g")
	checkHistorySameSummary(t, want, page.Groups[0])
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done?project="+source+"&goal="+url.QueryEscape(source+"/g")), &page)
	compareEqual(t, []int{page.Total, len(page.Groups)}, []int{1, 1})
	checkHistorySameSummary(t, want, page.Groups[0])
}

func checkHistoryMissingTime(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	project, s := projectStore(t)
	writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: project}})
	seedHistoryLast(t, ctx, s, "goal-review")
	historyTransition(t, ctx, s, "g", "goal-review", graph.Event{Kind: graph.AttemptMerged, Commit: "last-commit"}, historyC)
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	defer db.Close()
	for _, bad := range []string{"", "invalid", "0001-01-01T00:00:00Z"} {
		_, err := db.ExecContext(ctx, "UPDATE tasks SET updated_at=? WHERE goal_id='g' AND id='only'", bad)
		compareEqual(t, err, nil)
		var page historyPage
		decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done?q=visible-work"), &page)
		compareEqual(t, len(page.Groups), 1)
		g := page.Groups[0]
		compareEqual(t, []any{bad, g["goal_status"], g["goal_done"], g["goal_total"], g["completed_at"], g["activity_at"]}, []any{bad, "done", float64(3), float64(3), "", historyC})
	}
}
