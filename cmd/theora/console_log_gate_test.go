package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleLogGateProgress(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 7, 17, 0, time.UTC)
	progress := `{"step":4,"steps":5,"command":"go test {affected}","at":"2026-01-02T03:04:05Z","packages":10,"done":4,"failed":0,"next":"./core/engine"}`
	base := " · 4/5 go test {affected} · 3분 12초"
	packages := " · 패키지 4/10 완료"
	next := " · ./core/engine 결과 대기"
	for _, tc := range []struct {
		name, status, progress, want string
	}{
		{"running", "running", progress, base + packages + next},
		{"failed package", "running", strings.Replace(progress, `"failed":0`, `"failed":1`, 1), base + packages + " (실패 1)" + next},
		{"unknown total", "running", strings.Replace(progress, `"packages":10`, `"packages":0`, 1), base + " · 패키지 4개 완료" + next},
		{"no packages", "running", `{"step":2,"steps":5,"command":"go build ./...","at":"2026-01-02T03:04:05Z","packages":0,"done":0,"failed":0,"next":""}`, " · 2/5 go build ./... · 3분 12초"},
		{"59 seconds", "running", strings.Replace(progress, "03:04:05Z", "03:06:18Z", 1), " · 4/5 go test {affected} · 59초" + packages + next},
		{"succeeded", "succeeded", progress, ""},
		{"failed", "failed", progress, ""},
		{"interrupted", "interrupted", progress, ""},
		{"empty", "running", "", ""},
		{"not JSON", "running", "not JSON", ""},
		{"null", "running", "null", ""},
		{"empty object", "running", "{}", ""},
		{"invalid time", "running", strings.Replace(progress, "2026-01-02T03:04:05Z", "invalid", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := store.Run{Stage: "gate", Status: tc.status, Progress: tc.progress}
			if got := gateProgressLabel(run, now); got != tc.want {
				t.Fatalf("label=%q, want %q", got, tc.want)
			}
		})
	}
	run := store.Run{ID: 3, Stage: "gate", Status: "running", Attempt: 1, Round: 1, Progress: progress}
	want := base + packages + next
	if header := consoleLogRow(store.TaskLogRun{Run: run}, now)["header"].(string); !strings.HasSuffix(header, want) {
		t.Fatalf("top-level header: %q", header)
	}
	run.Worktree = filepath.Join("worktrees", "integration")
	rows := consoleLogRows([]store.TaskLogRun{
		{Run: store.Run{ID: 2, Stage: "merge", Status: "running", Attempt: 1, Round: 1}},
		{Run: run},
	}, now)
	gates := rows[0]["gates"].([]consoleRow)
	if len(rows) != 1 || len(gates) != 1 || gates[0]["header"] != "병합 tree gate · run 3 [running]"+want {
		t.Fatalf("folded headers: %+v", rows)
	}
	if !strings.HasSuffix(rows[0]["header"].(string), mergedGateRunning) || strings.Contains(rows[0]["header"].(string), "패키지") {
		t.Fatalf("merge header changed: %s", rows[0]["header"])
	}
	run.Stage = "implement"
	if got := gateProgressLabel(run, now); got != "" {
		t.Fatalf("non-gate label: %q", got)
	}
	t.Run("stored headers", checkConsoleGateProgressReads)
}

func checkConsoleGateProgressReads(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	ctx := context.Background()
	candidate := startLogRun(t, s, 1, 1, "gate", "candidate")
	startLogRun(t, s, 1, 1, "merge", "")
	merged := startLogRun(t, s, 1, 1, "gate", filepath.Join(dir, "worktrees", "integration"))
	progress := `{"step":4,"steps":5,"command":"go test {affected}","at":"2026-01-02T03:04:05Z","packages":10,"done":4,"failed":0,"next":"./core/engine"}`
	for _, id := range []int64{candidate, merged} {
		if err := s.SetRunProgress(ctx, id, progress); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"", "?after=99"} {
		rows := foldedLog(t, s, dir, query)
		if len(rows) != 2 || len(rows[1].Gates) != 1 {
			t.Fatalf("%s rows: %+v", query, rows)
		}
		for _, row := range []foldedLogRow{rows[0], rows[1].Gates[0]} {
			if !strings.Contains(row.Header, " · 4/5 go test {affected} · ") || !strings.HasSuffix(row.Header, " · 패키지 4/10 완료 · ./core/engine 결과 대기") {
				t.Fatalf("stored running header: %q", row.Header)
			}
		}
	}
	for _, id := range []int64{candidate, merged} {
		if err := s.FinishRun(ctx, id, "succeeded", "", `{"affected":["./one","./two"],"output":"not in header"}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	full, err := s.TaskLog(ctx, ref, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestTaskLog(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	checkFinishedGateHeaders(t, full)
	checkFinishedGateHeaders(t, latest)
}

func checkFinishedGateHeaders(t *testing.T, runs []store.TaskLogRun) {
	rows := consoleLogRows(runs, time.Date(2026, 1, 2, 3, 7, 17, 0, time.UTC))
	for _, row := range []consoleRow{rows[0], rows[1]["gates"].([]consoleRow)[0]} {
		if !strings.HasSuffix(row["header"].(string), " [succeeded] · 테스트 대상 2개 패키지") {
			t.Fatalf("stored finished header: %q", row["header"])
		}
	}
}

type foldedLogRow struct {
	Run    int64
	Header string
	Open   bool
	Events []struct{ Seq int64 }
	Gates  []foldedLogRow
}

func startLogRun(t *testing.T, s *store.Store, attempt, round int, stage, worktree string) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "t", Attempt: attempt, Round: round, Stage: stage, Worktree: worktree, StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func finishLogRun(t *testing.T, s *store.Store, id int64, status string) {
	failure := graph.Failure("")
	if status == "failed" {
		failure = graph.MergedGateFailed
	}
	if err := s.FinishRun(context.Background(), id, status, failure, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func appendLogNote(t *testing.T, s *store.Store, id int64, kind string) {
	if err := s.AppendEvent(context.Background(), id, kind, `{"message":"x"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func foldedLog(t *testing.T, s *store.Store, dir, query string) []foldedLogRow {
	var rows []foldedLogRow
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/log/g/t"+query)), &rows); err != nil {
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

func TestConsoleLogFoldsMergedGate(t *testing.T) {
	t.Parallel()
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
}

type foldedGateIDs struct{ candidate, merge, first, second int64 }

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
	t.Parallel()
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

func TestConsoleSnapshotMergedGateStage(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	stage := func() (any, any) {
		d, err := consoleSnapshot(context.Background(), s, dir)
		if err != nil || len(d.Tasks) != 1 {
			t.Fatal(d.Tasks, err)
		}
		return d.Tasks[0]["stage"], d.Tasks[0]["round"]
	}
	candidate := startLogRun(t, s, 1, 2, "gate", filepath.Join(dir, ".theora", "worktrees", "g-t-1"))
	if got, round := stage(); got != "gate" || round != 2 {
		t.Fatalf("candidate gate stage: %v %v", got, round)
	}
	finishLogRun(t, s, candidate, "succeeded")
	startLogRun(t, s, 1, 2, "merge", "")
	if got, round := stage(); got != "merge" || round != 2 {
		t.Fatalf("merge stage: %v %v", got, round)
	}
	startLogRun(t, s, 1, 2, "gate", filepath.Join(dir, ".theora", "worktrees", "integration"))
	if got, round := stage(); got != "merge" || round != 2 {
		t.Fatalf("merged gate stage: %v %v", got, round)
	}
}

func TestConsoleLogNestedSections(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	script := servedConsoleText(t, handler, "/static/console.js")
	style := servedConsoleText(t, handler, "/static/console.css")
	load := consoleScriptRange(t, script, "async function loadLog(", "function drawLogRun(")
	requireConsoleText(t, load, "drawLogRun(section,run,key)", "'<div class=\"run-heading\"></div>'")
	draw := consoleScriptRange(t, script, "function drawLogRun(", "function logPair(")
	requireConsoleText(t, draw, "paintRunHeading(section,run.header)", "appendLogEvent(section,e,run.open,key)", "for(const gate of run.gates||[])", "let nested=$('log-run-'+gate.run)", "if(!nested){nested=document.createElement('section');nested.className='run-nested';nested.id='log-run-'+gate.run;nested.innerHTML='<div class=\"run-nested-heading\"></div>';section.append(nested);}", "drawLogRun(nested,gate,key)")
	if strings.Contains(draw, "run-heading\"") || strings.Index(draw, "for(const gate of run.gates") < strings.Index(draw, "if(!run.open)for(") {
		t.Fatal("nested gates must use their own heading and follow the parent events")
	}
	pair := consoleScriptRange(t, script, "function logPair(", "function paintRunHeading(")
	requireConsoleText(t, pair, "section.querySelectorAll(':scope>.event')")
	row := consoleScriptRange(t, script, "function drawLogRow(", "function toggleEventDetail(")
	requireConsoleText(t, row, "const next=section.querySelector(':scope>.event-waiting')||section.querySelector(':scope>.run-nested');section.insertBefore(line,next);")
	model := consoleScriptRange(t, script, "function appendModelEvent(", "function appendLogEvent(")
	requireConsoleText(t, model, "if(open)ensureWaiting(section)")
	waiting := consoleScriptRange(t, script, "function ensureWaiting(", "async function openTask(")
	requireConsoleText(t, waiting, "section.insertBefore(waiting,section.querySelector(':scope>.run-nested'))")
	requireConsoleText(t, style, ".run-nested{margin-left:12px;border-left:1px solid var(--line)}", ".run-nested-heading{display:flex;align-items:center;height:32px;padding:0 8px;background:var(--bg-sub);color:var(--text);font-size:12px;font-weight:500;overflow:hidden}")
	nested := style[strings.Index(style, ".run-nested-heading{"):]
	if strings.Contains(nested[:strings.Index(nested, "}")], "sticky") {
		t.Fatal("nested heading must not stick")
	}
}
