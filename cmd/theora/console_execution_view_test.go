package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func openProjectionSQL(project string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)"}}.Encode()
	return sql.Open("sqlite", u.String())
}

func projectionWrite(project, text string) error {
	db, err := openProjectionSQL(project)
	if err != nil {
		return err
	}
	return execProjectionSQL(db, text)
}

func execProjectionSQL(db *sql.DB, text string) error {
	_, err := db.Exec(text)
	return errors.Join(err, db.Close())
}

func projectionSQL(t *testing.T, project, text string) {
	if err := projectionWrite(project, text); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionProjectionConnections(t *testing.T) {
	project, _ := executionTestProject(t)
	db, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Keep the first connection checked out so Conn must open another one.
	for i := 0; i < 2; i++ {
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var wait int
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&wait); err != nil || wait != 5000 {
			t.Fatal("fixture connection writer wait", i, wait, err)
		}
	}
	if err := projectionWrite(project, "UPDATE absent_projection_table SET id=1"); err == nil || !strings.Contains(err.Error(), "absent_projection_table") {
		t.Fatal("invalid fixture SQL error lost", err)
	}
}

func TestProjectionSQLBusyTimeout(t *testing.T) {
	project, _ := executionTestProject(t)
	// This CHECK runs inside the very connection executing the fixture SQL.
	projectionSQL(t, project, `CREATE TEMP TABLE timeout_check(ms INTEGER CHECK(ms=5000));
	 INSERT INTO timeout_check SELECT timeout FROM pragma_busy_timeout`)
	db, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	// Keeping the first connection checked out forces a second physical one.
	first, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := first.Close(); err != nil {
			t.Error(err)
		}
	}()
	var ms int
	if err := first.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&ms); err != nil || ms != 5000 {
		t.Fatalf("first connection timeout=%d: %v", ms, err)
	}
	// No idle connections survive: each query below opens and retires a new one.
	db.SetMaxIdleConns(0)
	for i := 0; i < 2; i++ {
		if err := db.QueryRow("PRAGMA busy_timeout").Scan(&ms); err != nil || ms != 5000 {
			t.Fatalf("replacement %d timeout=%d: %v", i, ms, err)
		}
	}
	if closed := db.Stats().MaxIdleClosed; closed != 2 {
		t.Fatalf("retired connections=%d; want 2", closed)
	}
	t.Log("fixture execution, simultaneous connection and two replacement connections: busy_timeout=5000")
}

func TestExecutionProjectionWriter(t *testing.T) {
	project, s := executionTestProject(t)
	db, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE run_control SET auto_start=1"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- projectionWrite(project, "UPDATE run_control SET auto_start=0") }()
	awaitProjectionWriter(t, ctx, done)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("fixture write after concurrent writer committed", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if control, err := s.ExecutionControl(ctx); err != nil || control.AutoStart {
		t.Fatal("fixture update not applied", control, err)
	}
}

func awaitProjectionWriter(t *testing.T, ctx context.Context, done <-chan error) {
	stack := make([]byte, 1<<20)
	for {
		for _, trace := range strings.Split(string(stack[:runtime.Stack(stack, true)]), "goroutine ") {
			if strings.Contains(trace, ".projectionWrite(") && strings.Contains(trace, "modernc.org/sqlite") && strings.Contains(trace, "time.Sleep(") {
				return
			}
		}
		select {
		case err := <-done:
			t.Fatal("fixture write did not wait for concurrent writer", err)
		default:
		}
		if err := (clock{}).Wait(ctx, time.Millisecond); err != nil {
			t.Fatal("fixture write never entered SQLite busy wait", err, string(stack[:runtime.Stack(stack, true)]))
		}
	}
}

func TestProjectionSQLInvalidStatement(t *testing.T) {
	project, s := executionTestProject(t)
	db, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	err = execProjectionSQL(db, `UPDTE run_control SET auto_start=1`)
	if err == nil || !strings.Contains(err.Error(), "syntax error") {
		t.Fatalf("invalid SQL must report a syntax error: %v", err)
	}
	t.Logf("invalid SQL propagated: %v", err)
	if state, err := s.ExecutionControl(context.Background()); err != nil || state.AutoStart {
		t.Fatalf("invalid statement changed fixture state: %+v, %v", state, err)
	}
}

func TestProjectionSQLWriterContention(t *testing.T) {
	args := os.Args
	if len(args) >= 4 && args[len(args)-3] == "projection-writer" {
		runProjectionSQLChild(t, args[len(args)-2], args[len(args)-1])
		return
	}
	project, _ := executionTestProject(t)
	projectionSQL(t, project, `UPDATE run_control SET command_generation=0`)
	writer, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	writer.SetMaxOpenConns(1)
	defer func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := writer.Exec(`BEGIN IMMEDIATE; UPDATE run_control SET command_generation=10`); err != nil {
		t.Fatal(err)
	}
	// A separate test process executes the same fixture path. No goroutine or
	// sleep is needed: a read deadline asserts that it cannot finish under the
	// writer lock; committing then lets its single Exec finish.
	peer := startProjectionSQLChild(t, project)
	if err := peer.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var result [1]byte
	n, err := peer.Read(result[:])
	var timeout net.Error
	if n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("fixture finished while writer held the lock: %q, %v", result[:n], err)
	}
	if _, err := writer.Exec("COMMIT"); err != nil {
		t.Fatal(err)
	}
	if err := peer.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(peer)
	if err != nil || string(out) != "ok" {
		t.Fatalf("fixture write after writer commit: %q, %v", out, err)
	}
	var generation int
	if err := writer.QueryRow("SELECT command_generation FROM run_control").Scan(&generation); err != nil || generation != 11 {
		t.Fatalf("lost writer or fixture update: generation=%d, %v", generation, err)
	}
	t.Log("fixture remained pending under writer lock; after commit both writes persisted, generation=11")
}

func startProjectionSQLChild(t *testing.T, project string) net.Conn {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := listener.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestProjectionSQLWriterContention$", "--", "projection-writer", project, listener.Addr().String())
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer cancel()
		if t.Failed() {
			cancel()
		}
		if err := cmd.Wait(); err != nil {
			t.Error("fixture child:", err)
		}
	})
	peer, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := peer.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
	})
	if err := peer.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	if _, err := io.ReadFull(peer, ready[:]); err != nil || ready[0] != 'r' {
		t.Fatalf("fixture child not ready: %q, %v", ready, err)
	}
	return peer
}

func runProjectionSQLChild(t *testing.T, project, address string) {
	peer, err := net.DialTimeout("tcp", address, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := peer.Close(); err != nil {
			t.Error(err)
		}
	}()
	db, err := openProjectionSQL(project)
	if err != nil {
		t.Fatal(err)
	}
	// Open the physical connection before telling the parent to check blocking.
	if err := db.Ping(); err != nil {
		t.Fatal(errors.Join(err, db.Close()))
	}
	if _, err := peer.Write([]byte("r")); err != nil {
		t.Fatal(errors.Join(err, db.Close()))
	}
	err = execProjectionSQL(db, `UPDATE run_control SET command_generation=command_generation+1`)
	if err != nil {
		if _, sendErr := fmt.Fprint(peer, err); sendErr != nil {
			t.Error(sendErr)
		}
		t.Fatal(err)
	}
	if _, err := peer.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
}

func projectionRows(t *testing.T, s *store.Store) map[string]consoleRow {
	_, rows, _, err := consoleTasks(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]consoleRow{}
	for _, row := range rows {
		byID[fmt.Sprint(row["goal"], "/", row["id"])] = row
	}
	return byID
}

func TestExecutionProjection(t *testing.T) {
	log := consoleExecutionEvidence(t)
	project, s := executionTestProject(t)
	ctx := context.Background()
	tasks := []graph.Task{}
	for _, id := range []string{"idle", "queued", "paused", "restart", "active", "stop", "goal-review"} {
		tasks = append(tasks, graph.Task{GoalID: "view", ID: id, Status: graph.ReadyStatus})
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "view"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	projectionSQL(t, project, `UPDATE run_control SET command_generation=8;
	 UPDATE tasks SET execution_selected=1,command_generation=7 WHERE id IN ('queued','restart','active','goal-review');
	 UPDATE tasks SET status='paused' WHERE id IN ('paused','restart');
	 UPDATE tasks SET status='running',attempt=1 WHERE id IN ('active','stop')`)
	for _, id := range []string{"active", "stop"} {
		if _, err := s.StartRun(ctx, store.Run{GoalID: "view", TaskID: id, Attempt: 1, Stage: "implement", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	for id, stage := range map[string]string{"idle": "maestro", "queued": "design", "paused": "brief"} {
		if _, err := s.StartRun(ctx, store.Run{GoalID: "view", TaskID: id, Stage: stage, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	review, _, err := s.StartGoalReviewRun(ctx, "view", "goal-review", store.DesignHash(""), time.Now())
	if err != nil || review == 0 {
		t.Fatal(review, err)
	}
	checkExecutionProjection(t, project, s, log, review)
}

func checkExecutionProjection(t *testing.T, project string, s *store.Store, log func(string, ...any), review int64) {
	ctx := context.Background()
	rows := projectionRows(t, s)
	for id, want := range map[string]string{"idle": "unselected", "queued": "waiting", "paused": "paused", "restart": "waiting", "active": "active", "stop": "stopping", "goal-review": "active"} {
		state := rows["view/"+id]["execution"].(consoleRow)
		if state["state"] != want || state["generation"] != int64(8) {
			t.Fatalf("%s: %+v", id, state)
		}
		log("%s: %s", id, mustProjectionJSON(t, rows["view/"+id]))
	}
	checkConsoleTaskFields(t, rows["view/goal-review"], consoleRow{"status": graph.ReadyStatus, "stage": "goal_review", "attempt": 0})
	state := rows["view/goal-review"]["execution"].(consoleRow)
	if state["active_run_id"] != review || state["goal_review_run_id"] != review {
		t.Fatal("lost slot-free review owner", state)
	}
	d, err := consoleSnapshot(ctx, s, project)
	if err != nil || d.Counts["running"] != 3 || d.Counts["paused"] != 2 {
		t.Fatal(d.Counts, err)
	}
	log("snapshot counts=%v execution=%v", d.Counts, d.Execution)
	checkProjectionDetails(t, s, rows, log)
	if err := s.FinishRun(ctx, review, "interrupted", graph.Interrupted, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	projectionSQL(t, project, `UPDATE tasks SET status='paused',execution_selected=0 WHERE id='goal-review'`)
	if row := projectionRows(t, s)["view/goal-review"]; row["execution"].(consoleRow)["active"] != false || row["status"] != graph.Paused {
		t.Fatal("closed review remained active", row)
	}
}

func checkProjectionDetails(t *testing.T, s *store.Store, rows map[string]consoleRow, log func(string, ...any)) {
	ctx := context.Background()
	for _, id := range []string{"paused", "restart", "goal-review", "stop"} {
		detail, err := consoleTask(ctx, s, "view/"+id)
		if err != nil || mustProjectionJSON(t, detail["execution"]) != mustProjectionJSON(t, rows["view/"+id]["execution"]) {
			t.Fatal("detail disagrees", id, detail, err)
		}
	}
	var text bytes.Buffer
	if err := statusOutput(ctx, s, nil, &text); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"running 3 · paused 2", "ready · active", "paused · waiting", "running · stopping", "generation=8"} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("missing %q: %s", want, &text)
		}
	}
	log("CLI:\n%s", &text)
}

func mustProjectionJSON(t *testing.T, value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExecutionProjectionSource(t *testing.T) {
	log := consoleExecutionEvidence(t)
	a, sa, b, sb, id, _, h := consoleExecutionFixture(t)
	readyConsoleExecution(t, a)
	readyConsoleExecution(t, b)
	own := consoleProjectSources(a).Sources[0].ID
	first := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "start", "g/b", 0))
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body)
	}
	var delayed map[string]any
	if err := json.Unmarshal(first.Body.Bytes(), &delayed); err != nil {
		t.Fatal(err)
	}
	log("delayed first response: %s", first.Body)
	second := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "stop", "g/b", 1))
	if second.Code != 200 {
		t.Fatal(second.Code, second.Body)
	}
	var latest map[string]any
	if err := json.Unmarshal(second.Body.Bytes(), &latest); err != nil {
		t.Fatal(err)
	}
	view := checkProjectionReply(t, latest, id)
	log("latest response: %s", second.Body)
	checkProjectionSources(t, a, sa, b, sb, id, own, delayed, view, h, log)
}

func TestExecutionProjectionAfterCommand(t *testing.T) {
	for _, mode := range []string{"latest", "read-error"} {
		t.Run(mode, func(t *testing.T) { hubCommand(t, "projection", mode) })
	}
}

func checkProjectionAfterCommand(t *testing.T, mode string) {
	log := consoleExecutionEvidence(t)
	hub := &changeHub{}
	store.SetCommitNotifier(hub.commit)
	a, _, b, sb, id, c, h := consoleExecutionFixture(t)
	closeHub, err := startChangeHub(context.WithValue(t.Context(), changeHubKey{}, hub), a, c.signals)
	if err != nil {
		t.Fatal(err)
	}
	defer closeHub()
	wake := readyConsoleExecution(t, b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("POST", "http://127.0.0.1:1234/execution", strings.NewReader(executionBody(id, "task", "start", "g/a", 0))).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	// Close flushes the command Store's commit callback before the source read.
	// Hold its UI publication while an independent writer changes the destination.
	c.signals.mu.Lock()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		done <- out
	}()
	func() {
		defer c.signals.mu.Unlock()
		select {
		case <-wake:
		case <-time.After(15 * time.Second):
			t.Fatal("command did not reach destination wake")
		}
		if mode == "read-error" {
			projectionSQL(t, b, `ALTER TABLE tasks RENAME TO missing_tasks`)
		} else if _, err := sb.SetExecutionAutoStart(context.Background(), true, 1); err != nil {
			t.Fatal(err)
		}
	}()
	select {
	case out := <-done:
		checkProjectionAfterReply(t, mode, id, out)
		log("command/latest-read boundary %s: %s", mode, out.Body)
	case <-time.After(15 * time.Second):
		t.Fatal("command response did not finish")
	}
}

func checkProjectionAfterReply(t *testing.T, mode, id string, out *httptest.ResponseRecorder) {
	var value map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if out.Code != 200 || value["accepted"] != true || value["generation"] != float64(1) {
		t.Fatal("lost accepted command", out.Code, value)
	}
	if mode == "read-error" {
		if value["state_error"] == nil || value["snapshot"] != nil {
			t.Fatal("read failure replaced acceptance or invented state", value)
		}
		return
	}
	view := value["snapshot"].(map[string]any)
	control := view["execution"].(map[string]any)
	if view["project"] != id || control["generation"] != float64(2) || control["auto_start"] != true {
		t.Fatal("reused pre-command state", value)
	}
}

func checkProjectionReply(t *testing.T, latest map[string]any, id string) map[string]any {
	view := latest["snapshot"].(map[string]any)
	if latest["accepted"] != true || view["project"] != id || view["execution"].(map[string]any)["generation"] != float64(2) {
		t.Fatal("no latest destination snapshot", latest)
	}
	for _, item := range view["tasks"].([]any) {
		row := item.(map[string]any)
		if row["project"] != id {
			t.Fatal("wrong source", row)
		}
		if row["goal"] == "g" && row["id"] == "b" && row["execution"].(map[string]any)["selected"] != false {
			t.Fatal("returned pre-command selection", row)
		}
	}
	return view
}

func checkProjectionSources(t *testing.T, a string, sa *store.Store, b string, sb *store.Store, id, own string, delayed, view map[string]any, h http.Handler, log func(string, ...any)) {
	stale := projectRequest(h, "POST", "/execution", "application/json", executionBody(id, "task", "start", "g/b", 1))
	if stale.Code != 409 {
		t.Fatal(stale.Code, stale.Body)
	}
	selectedConsoleExecution(t, sb, "g/a")
	selectedConsoleExecution(t, sa)
	data, err := consoleReadProjects(context.Background(), a, url.Values{})
	if err != nil || data.Partial || data.Execution[id]["generation"] != int64(2) || data.Execution[own]["generation"] != int64(0) {
		t.Fatal(data.Execution, err)
	}
	// Responses remain source- and command-stamped, even when delivered after a
	// later command or while another source with the same Task IDs is displayed.
	oldView := delayed["snapshot"].(map[string]any)
	if oldView["project"] == own || oldView["execution"].(map[string]any)["generation"] == view["execution"].(map[string]any)["generation"] {
		t.Fatal("late response indistinguishable from current state", delayed)
	}
	detail := projectRequest(h, "GET", "/api/task/g/a?project="+id, "", "")
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), `"project":"`+id+`"`) || !strings.Contains(detail.Body.String(), `"generation":2`) {
		t.Fatal(detail.Code, detail.Body)
	}
	log("stale command: %s; detail: %s", stale.Body, detail.Body)
	runConsoleExecutionProvider(t, b, sb, log)
	rows := projectionRows(t, sb)
	if rows["g/a"]["execution"].(consoleRow)["selected"] != true || rows["g/b"]["execution"].(consoleRow)["selected"] != false {
		t.Fatal("provider execution changed selection", rows)
	}
}

func TestExecutionProjectionOldProject(t *testing.T) {
	log := consoleExecutionEvidence(t)
	project, s := executionTestProject(t)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "old"}, []graph.Task{{GoalID: "old", ID: "a", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, project, 0)
	projectionSQL(t, project, `ALTER TABLE tasks DROP COLUMN execution_selected;
	 ALTER TABLE tasks DROP COLUMN command_generation;
	 ALTER TABLE goals DROP COLUMN first_request_order;
	 ALTER TABLE run_control DROP COLUMN execution_contract;
	 ALTER TABLE run_control DROP COLUMN auto_start;
	 ALTER TABLE run_control DROP COLUMN command_generation`)
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	r, err := store.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	view, err := consoleExecutionSnapshot(context.Background(), r, "old-source")
	if err != nil || view["execution"].(consoleRow)["supported"] != false {
		t.Fatal(view, err)
	}
	row := view["tasks"].([]consoleRow)[0]
	if row["status"] != graph.ReadyStatus || row["execution"] != nil {
		t.Fatal("changed old projection", row)
	}
	if _, err := consoleTask(context.Background(), r, "old/a"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("read migrated old database", err)
	}
	control, err := r.ExecutionControl(context.Background())
	if err != nil || control.Supported {
		t.Fatal(control, err)
	}
	log("old project read-only view: %s; database bytes unchanged", mustProjectionJSON(t, view))
}
