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
	requireConsoleText(t, model, "section.insertBefore(waiting,section.querySelector(':scope>.run-nested'))")
	requireConsoleText(t, style, ".run-nested{margin-left:12px;border-left:1px solid var(--line)}", ".run-nested-heading{padding:6px 8px;color:var(--muted);border-left:3px solid var(--line);overflow-wrap:anywhere}")
	nested := style[strings.Index(style, ".run-nested-heading{"):]
	if strings.Contains(nested[:strings.Index(nested, "}")], "sticky") {
		t.Fatal("nested heading must not stick")
	}
}
