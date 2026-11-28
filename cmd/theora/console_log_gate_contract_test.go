package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseConsoleLogFoldsMergedGate(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	integration := filepath.Join(dir, ".theora", "worktrees", "integration")
	candidate := startLogRun(t, s, 1, 1, "gate", filepath.Join(dir, ".theora", "worktrees", "g-t-1"))
	finishLogRun(t, s, candidate, "succeeded")
	merge := startLogRun(t, s, 1, 1, "merge", "")
	appendLogNote(t, s, merge, "note")
	first := startLogRun(t, s, 1, 1, "gate", integration)
	appendLogNote(t, s, first, "tool_result")
	finishLogRun(t, s, first, "failed")
	second := startLogRun(t, s, 1, 1, "gate", integration)
	appendLogNote(t, s, second, "tool_result")

	ids := foldedGateIDs{candidate, merge, first, second}
	after := checkOpenFoldedGate(t, foldedLog(t, s, dir, ""), ids)
	appendLogNote(t, s, second, "tool_result")
	finishLogRun(t, s, second, "succeeded")
	checkClosedFoldedGate(t, s, dir, after, ids)
	t.Run("restart", checkFoldedGateRestart)
	t.Run("checks progress and stopped check", checkConsoleLogChecksAndStopped)
}

func checkConsoleLogChecksAndStopped(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	review := startLogRun(t, s, 1, 1, "review", "")
	progress := fmt.Sprintf(`{"step":1,"steps":2,"command":"go test ./pkg","at":%q}`, at.Format(time.RFC3339))
	if err := s.SetRunProgress(context.Background(), review, progress); err != nil {
		t.Fatal(err)
	}
	run, err := s.LastRun(context.Background(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "review")
	if err != nil {
		t.Fatal(err)
	}
	if got := gateProgressLabel(run, at.Add(65*time.Second)); got != " · 1/2 go test ./pkg · 1분 5초" {
		t.Fatalf("review checks progress = %q", got)
	}
	if err := s.SetRunProgress(context.Background(), review, ""); err != nil {
		t.Fatal(err)
	}
	run, err = s.LastRun(context.Background(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "review")
	if err != nil {
		t.Fatal(err)
	}
	if got := gateProgressLabel(run, at.Add(90*time.Second)); got != "" {
		t.Fatalf("cleared review progress still shown: %q", got)
	}
	stoppedJSON := `{"stopped":{"commands":[{"argv":["go","test","./pkg"],"seconds":12.4,"tail":"last line","units":["b","c"]}]}}`
	if err := s.FinishRun(context.Background(), review, "failed", graph.StoppedCheck, stoppedJSON, at.Add(12*time.Second)); err != nil {
		t.Fatal(err)
	}
	merge := startLogRun(t, s, 1, 1, "merge", "")
	mergedGate := startLogRun(t, s, 1, 1, "gate", filepath.Join(dir, ".theora", "worktrees", "integration"))
	if err := s.FinishRun(context.Background(), mergedGate, "failed", graph.StoppedCheck, stoppedJSON, at.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), merge, "failed", graph.StoppedCheck, stoppedJSON, at.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	rows := foldedLog(t, s, dir, "")
	if len(rows) != 2 || !strings.Contains(rows[0].Header, " · 멈춤: go test ./pkg · 12초 · b, c") {
		t.Fatalf("stopped checks header missing position: %+v", rows)
	}
	if len(rows[1].Gates) != 1 || !strings.Contains(rows[1].Gates[0].Header, " · 멈춤: go test ./pkg · 12초 · b, c") {
		t.Fatalf("stopped merged gate header missing position: %+v", rows[1])
	}
	assertSSEStoppedHeaders(t, s)
}

func assertSSEStoppedHeaders(t *testing.T, s *store.Store) {
	t.Helper()
	runs, err := s.ScreenRuns(context.Background(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	msgs := screenLogs("p", screenView{}, screenView{runs: runs})
	if len(msgs) != 1 || msgs[0].event != "log" {
		t.Fatalf("SSE log messages = %+v", msgs)
	}
	sseRows := msgs[0].data.(consoleRow)["runs"].([]consoleRow)
	want := " · 멈춤: go test ./pkg · 12초 · b, c"
	if len(sseRows) != 2 || !strings.Contains(sseRows[0]["header"].(string), want) {
		t.Fatalf("SSE stopped checks header missing position: %+v", sseRows)
	}
	gates := sseRows[1]["gates"].([]consoleRow)
	if len(gates) != 1 || !strings.Contains(gates[0]["header"].(string), want) {
		t.Fatalf("SSE stopped merged gate header missing position: %+v", gates)
	}
}

func appendLogNote(t *testing.T, s *store.Store, id int64, kind string) {
	if err := s.AppendEvent(context.Background(), id, kind, `{"message":"x"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func checkClosedFoldedGate(t *testing.T, s *store.Store, dir string, after int64, ids foldedGateIDs) {
	rows := foldedLog(t, s, dir, "")
	if !reflect.DeepEqual(foldedRunIDs(rows), []int64{ids.candidate, ids.merge}) || !rows[1].Open {
		t.Fatalf("closed gate moved before open merge: %+v", rows)
	}
	if strings.Contains(rows[1].Header, "병합 tree gate") || rows[1].Gates[1].Header != fmt.Sprintf("병합 tree gate · run %d [succeeded]", ids.second) {
		t.Fatalf("closed gate headers: %+v", rows[1])
	}
	rows = foldedLog(t, s, dir, fmt.Sprintf("?after=%d", after))
	if !reflect.DeepEqual(foldedRunIDs(rows), []int64{ids.candidate, ids.merge}) || !reflect.DeepEqual(foldedRunIDs(rows[1].Gates), []int64{ids.first, ids.second}) {
		t.Fatalf("after response: %+v", rows)
	}
	if len(rows[1].Events) != 0 || len(rows[1].Gates[0].Events) != 0 || len(rows[1].Gates[1].Events) != 1 {
		t.Fatalf("after events: %+v", rows[1])
	}
	rows = foldedLog(t, s, dir, fmt.Sprintf("?run=%d", ids.first))
	if len(rows) != 1 || rows[0].Run != ids.first || !strings.HasPrefix(rows[0].Header, fmt.Sprintf("run %d ", ids.first)) || len(rows[0].Gates) != 0 {
		t.Fatalf("run filter gate row: %+v", rows)
	}
}

func checkFoldedGateRestart(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	integration := filepath.Join(dir, ".theora", "worktrees", "integration")
	m1 := startLogRun(t, s, 1, 1, "merge", "")
	g1 := startLogRun(t, s, 1, 1, "gate", integration)
	appendLogNote(t, s, g1, "tool_result")
	finishLogRun(t, s, g1, "succeeded")
	finishLogRun(t, s, m1, "succeeded")
	m2 := startLogRun(t, s, 1, 1, "merge", "")
	g2 := startLogRun(t, s, 1, 1, "gate", integration)
	appendLogNote(t, s, g2, "tool_result")
	otherRound := startLogRun(t, s, 1, 2, "gate", integration)
	otherAttempt := startLogRun(t, s, 2, 1, "gate", integration)
	for _, query := range []string{"", "?after=1"} {
		rows := foldedLog(t, s, dir, query)
		if !reflect.DeepEqual(foldedRunIDs(rows), []int64{m1, m2, otherRound, otherAttempt}) {
			t.Fatalf("%q top-level rows: %+v", query, rows)
		}
		if !reflect.DeepEqual(foldedRunIDs(rows[0].Gates), []int64{g1}) || !reflect.DeepEqual(foldedRunIDs(rows[1].Gates), []int64{g2}) {
			t.Fatalf("%q restart parents: %+v", query, rows)
		}
		if strings.Contains(rows[0].Header, "병합 tree gate") || !strings.HasSuffix(rows[1].Header, " · 병합 tree gate 중") {
			t.Fatalf("%q merge headers: %q %q", query, rows[0].Header, rows[1].Header)
		}
		if strings.HasPrefix(rows[2].Header, "병합 tree gate") || strings.HasPrefix(rows[3].Header, "병합 tree gate") {
			t.Fatalf("%q unrelated gates folded: %+v", query, rows)
		}
	}
	rows := foldedLog(t, s, dir, "?attempt=2")
	if !reflect.DeepEqual(foldedRunIDs(rows), []int64{otherAttempt}) {
		t.Fatalf("attempt filter: %+v", rows)
	}
}

func checkOpenFoldedGate(t *testing.T, rows []foldedLogRow, ids foldedGateIDs) int64 {
	if !reflect.DeepEqual(foldedRunIDs(rows), []int64{ids.candidate, ids.merge}) {
		t.Fatalf("top-level rows: %+v", rows)
	}
	parent := rows[1]
	if !reflect.DeepEqual(foldedRunIDs(parent.Gates), []int64{ids.first, ids.second}) || len(rows[0].Gates) != 0 || len(parent.Events) != 1 {
		t.Fatalf("merge gates: %+v", parent)
	}
	if !strings.HasSuffix(parent.Header, " · 병합 tree gate 중") || !strings.HasPrefix(parent.Header, fmt.Sprintf("run %d ", ids.merge)) {
		t.Fatalf("open gate merge header: %q", parent.Header)
	}
	if parent.Gates[0].Header != fmt.Sprintf("병합 tree gate · run %d [failed]", ids.first) || parent.Gates[0].Open || len(parent.Gates[0].Events) != 1 {
		t.Fatalf("closed gate row: %+v", parent.Gates[0])
	}
	if parent.Gates[1].Header != fmt.Sprintf("병합 tree gate · run %d [running]", ids.second) || !parent.Gates[1].Open || len(parent.Gates[1].Events) != 1 {
		t.Fatalf("open gate row: %+v", parent.Gates[1])
	}
	return parent.Gates[1].Events[0].Seq
}

func finishLogRun(t *testing.T, s *store.Store, id int64, status string) {
	failure := graph.Failure("")
	if status == "failed" {
		failure = graph.MergedGateFailed
	}
	if err := s.FinishRun(context.Background(), id, status, failure, `{}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func foldedLog(t *testing.T, s *store.Store, dir, query string) []foldedLogRow {
	var rows []foldedLogRow
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/G-1/T-1"+query)), &rows); err != nil {
		t.Fatal(err)
	}
	var check func([]foldedLogRow)
	check = func(rows []foldedLogRow) {
		for _, row := range rows {
			if row.Gates == nil {
				t.Fatalf("row without gates array: %+v", row)
			}
			check(row.Gates)
		}
	}
	check(rows)
	return rows
}

func foldedRunIDs(rows []foldedLogRow) []int64 {
	ids := []int64{}
	for _, row := range rows {
		ids = append(ids, row.Run)
	}
	return ids
}

func startLogRun(t *testing.T, s *store.Store, attempt, round int, stage, worktree string) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: attempt, Round: round, Stage: stage, Worktree: worktree, StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type foldedGateIDs struct{ candidate, merge, first, second int64 }

type foldedLogRow struct {
	Run    int64
	Header string
	Open   bool
	Events []struct{ Seq int64 }
	Gates  []foldedLogRow
}
