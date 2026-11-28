package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseScreenBaseFirst(t *testing.T) {
	t.Run("ActiveHumanQuestions", checkScreenHumanQuestions)
	t.Run("TaskInputLog", checkScreenTaskInputLog)
	t.Run("FirstScreenRows", checkScreenFirstRows)
	testHome(t)
	project, s := projectStore(t)
	ref := seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(t.Context(), id, "note", `{"question":"before"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	signals := screenSignals(t.Context(), project)
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	if base.event != "base" {
		t.Fatal(base)
	}
	sources := base.data["sources"].([]any)
	source := sources[0].(map[string]any)
	if len(sources) != 1 || source["after"] != float64(1) || source["snapshot"] == nil {
		t.Fatal(base)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	signals.change(project, []string{"tasks"})
	if row := screenFind(t, screenBatch(t, events), "rows"); row.data["source"] != source["project"] {
		t.Fatal(row)
	}

	again := openScreen(t, signals, project, "")
	base = nextScreen(t, again)
	task := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)["tasks"].([]any)[0].(map[string]any)
	if task["status"] != "running" {
		t.Fatal(task)
	}
}

func checkScreenTaskInputLog(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	_, err := s.SelectExecution(t.Context(), store.ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-1"})
	designOK(t, err)
	run := seedRun(t, s, "implement", 1)
	signals := screenSignals(t.Context(), project)
	events := openScreen(t, signals, project, "")
	nextScreen(t, events)
	designOK(t, s.Tell(t.Context(), ref, "answer", "human"))
	signals.change(project, []string{"task_inputs"})
	rows := screenFind(t, screenBatch(t, events), "rows").data["tasks"].([]any)
	pending := rows[0].(map[string]any)["pending_inputs"].([]any)
	compareEqual(t, len(pending), 1)
	input := pending[0].(map[string]any)
	compareEqual(t, []any{input["kind"], input["question"], input["body"]}, []any{"human_answer", float64(question), nil})
	id := int64(input["id"].(float64))
	designOK(t, s.AppendTaskRequest(t.Context(), run, `{"Keep":2,"Append":[{"item":{"type":"message"}}]}`, []int64{id}, time.Now()))
	signals.change(project, []string{"events", "task_inputs"})
	batch := screenBatch(t, events)
	log := screenFind(t, batch, "log").data
	runs := log["runs"].([]any)
	compareEqual(t, len(runs), 1)
	wire := runs[0].(map[string]any)["events"].([]any)[0].(map[string]any)
	var httpRuns []struct{ Events []consoleRow }
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/log/G-1/T-1?run="+fmt.Sprint(run)), &httpRuns)
	compareEqual(t, len(httpRuns), 1)
	for _, key := range []string{"label", "text", "inputs", "more"} {
		compareEqual(t, wire[key], httpRuns[0].Events[0][key])
	}
	compareEqual(t, []any{wire["label"], wire["text"], wire["inputs"]}, []any{"입력", fmt.Sprintf("입력 %d(사람 답) 전달 · 대화 3개", id), []any{map[string]any{"id": float64(id), "kind": "human_answer", "question": float64(question)}}})
	changed := screenFind(t, batch, "rows").data["tasks"].([]any)[0].(map[string]any)
	compareEqual(t, changed["pending_inputs"], []any{})
}

func checkScreenFirstRows(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ctx := t.Context()
	for _, title := range []string{"done", "closed"} {
		tasks := []graph.Task{{ID: "1", Title: "First", Spec: "s", Touches: []string{"a.txt"}, Status: graph.ReadyStatus}, {ID: "2", Title: "Last", Spec: "s", Touches: []string{"z.txt"}, Status: graph.ReadyStatus}}
		_, _, err := s.RegisterGoal(ctx, graph.Goal{Title: title, Spec: "s"}, tasks, nil)
		designOK(t, err)
	}
	db := compareDB(t, project)
	compareSQL(t, db, "UPDATE tasks SET status='done',merged_commit='abc' WHERE goal_id='G-1'")
	_, err := s.CloseGoal(ctx, "G-2", "retired", "human")
	designOK(t, err)
	_, _, err = s.RegisterGoal(ctx, graph.Goal{Title: "Open", Spec: "s"}, []graph.Task{{ID: "1", Title: "Current", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, []graph.Edge{{FromGoal: "G-1", From: "T-1", To: "1"}})
	designOK(t, err)
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "G-4", Title: "No tasks"}, nil, nil))
	var snapshot map[string]any
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/snapshot"), &snapshot)
	checkFirstScreenSnapshot(t, snapshot)
	signals := screenSignals(ctx, project)
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	compareEqual(t, base.event, "base")
	view := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	checkFirstScreenSnapshot(t, view)
	finished := view["finished"].(map[string]any)
	checkScreenFinishedRevision(t, signals, events, project, finished["rev"].(string))
}

func checkScreenFinishedRevision(t *testing.T, signals *consoleSignals, events <-chan screenWire, project, rev string) {
	db := compareDB(t, project)
	compareSQL(t, db, "UPDATE tasks SET title='Changed open Task' WHERE goal_id='G-3'")
	signals.change(project, []string{"tasks"})
	openRows := screenFind(t, screenBatch(t, events), "rows").data
	compareEqual(t, openRows["finished"], nil)
	for _, sql := range []string{
		"UPDATE goals SET title='Changed finished' WHERE id='G-1'",
		"UPDATE goals SET summary='Changed summary' WHERE id='G-2'",
		"UPDATE goals SET issue=42 WHERE id='G-1'",
		"UPDATE tasks SET status='done',merged_commit='abc' WHERE goal_id='G-3'",
	} {
		compareSQL(t, db, sql)
		signals.change(project, []string{"tasks", "goals"})
		rows := screenFind(t, screenBatch(t, events), "rows").data
		finished := rows["finished"].(map[string]any)
		if len(finished) != 4 || finished["rev"] == rev || finished["rev"] == "" {
			t.Fatal("finished header change did not publish a complete new revision", rows)
		}
		rev = finished["rev"].(string)
	}
	compareSQL(t, db, "UPDATE tasks SET title='Only task title' WHERE goal_id='G-1'")
	signals.change(project, []string{"tasks"})
	for _, row := range screenBatch(t, events) {
		if row.event == "rows" && row.data["finished"] != nil {
			t.Fatal("Task-only edit changed finished revision", row)
		}
	}
}

func checkFirstScreenSnapshot(t *testing.T, view map[string]any) {
	t.Helper()
	if _, exists := view["goal_tasks"]; exists {
		t.Fatal("base sent all Goal tasks", view)
	}
	compareEqual(t, len(view["tasks"].([]any)), 1)
	graphRows := view["graph_tasks"].([]any)
	compareEqual(t, len(graphRows), 1)
	predecessor := graphRows[0].(map[string]any)
	compareEqual(t, []any{predecessor["goal"], predecessor["id"]}, []any{"G-1", "T-1"})
	keys := map[string]bool{}
	for _, field := range []string{"tasks", "graph_tasks"} {
		for _, raw := range view[field].([]any) {
			row := raw.(map[string]any)
			keys[row["goal"].(string)+"/"+row["id"].(string)] = true
		}
	}
	compareEqual(t, keys, map[string]bool{"G-3/T-7": true, "G-1/T-1": true})
	goals := view["goals"].([]any)
	compareEqual(t, len(goals), 1)
	goal := goals[0].(map[string]any)
	compareEqual(t, []any{goal["id"], goal["first_task"], goal["status"]}, []any{"G-3", "T-7", "open"})
	finished := view["finished"].(map[string]any)
	compareEqual(t, []any{finished["goals"], finished["done"], finished["total"], len(finished)}, []any{float64(3), float64(3), float64(6), 4})
	if rev, ok := finished["rev"].(string); !ok || len(rev) != 64 {
		t.Fatal("missing finished digest", finished)
	}
}

func checkScreenHumanQuestions(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	qa, qb := consoleHumanScope(t, sa, a), consoleHumanScope(t, sb, b)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	sources := consoleProjectSources(a).Sources
	signals := screenSignals(t.Context(), a)
	query := "?project=" + sources[0].ID + "," + sources[1].ID
	events := openScreen(t, signals, a, query)
	base := nextScreen(t, events)
	compareEqual(t, base.event, "base")
	compareEqual(t, len(base.data["sources"].([]any)), 2)
	for i, raw := range base.data["sources"].([]any) {
		row := raw.(map[string]any)
		compareEqual(t, row["project"], sources[i].ID)
		checkScreenHumanInbox(t, row["snapshot"].(map[string]any), sources[i], [][3]int64{qa, qb}[i][1:])
	}
	out := projectRequest(designFresh(a, sa), "POST", "/task/tell?project="+sources[1].ID, "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=first+answer")
	designStatus(t, out, 200, "")
	signals.change(b, []string{"events", "task_inputs"})
	changed := screenFind(t, screenBatch(t, events), "rows").data
	compareEqual(t, changed["source"], sources[1].ID)
	compareEqual(t, changed["inbox"], nil)
	tasks := changed["tasks"].([]any)
	compareEqual(t, len(tasks), 1)
	task := tasks[0].(map[string]any)
	compareEqual(t, []any{task["goal"], task["id"]}, []any{"G-1", "T-1"})
	questions := task["human_questions"].([]any)
	compareEqual(t, len(questions), 1)
	compareEqual(t, questions[0].(map[string]any)["seq"], float64(qb[1]))
	again := nextScreen(t, openScreen(t, signals, a, query))
	compareEqual(t, len(again.data["sources"].([]any)), 2)
	for i, raw := range again.data["sources"].([]any) {
		row := raw.(map[string]any)
		want := qa[1:]
		if i == 1 {
			want = []int64{qb[1], qb[2]}
		}
		checkScreenHumanInbox(t, row["snapshot"].(map[string]any), sources[i], want)
	}
}

func checkScreenHumanInbox(t *testing.T, data map[string]any, source consoleProjectSource, want []int64) {
	inbox := data["inbox"].([]any)
	compareEqual(t, len(inbox), len(want))
	seen := map[int64]bool{}
	for _, raw := range inbox {
		row := raw.(map[string]any)
		compareEqual(t, []any{row["kind"], row["project"], row["project_name"]}, []any{"human_question", source.ID, source.Name})
		seq := int64(row["question_seq"].(float64))
		goal, task := "G-1", "T-1"
		if seq == want[len(want)-1] {
			goal, task = "G-2", "T-2"
		}
		compareEqual(t, []any{row["goal"], row["task"], row["text"], row["instruction"], row["reason"]}, []any{goal, task, nil, nil, nil})
		if row["chat"] == nil || row["title"] == "" {
			t.Fatal("question link missing", row)
		}
		seen[seq] = true
	}
	for _, seq := range want {
		compareEqual(t, seen[seq], true)
	}
}

func caseScreenRemovedKeys(t *testing.T) {
	testHome(t)
	old := consoleRow{"tasks": []consoleRow{{"goal": "G-1", "id": "T-1"}, {"goal": "G-1", "id": "T-2"}}, "goals": []consoleRow{{"id": "G-1"}}}
	next := consoleRow{"tasks": []consoleRow{{"goal": "G-1", "id": "T-2"}}, "goals": []consoleRow{}}
	got := screenRows(old, next)
	want := consoleRow{"removed": consoleRow{"tasks": []consoleRow{{"goal": "G-1", "id": "T-1"}}, "goals": []consoleRow{{"goal": nil, "id": "G-1"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func caseScreenRowsOnlyChanged(t *testing.T) {
	t.Run("ListRows", checkScreenListRead)
	testHome(t)
	project, s := projectStore(t)
	tasks := []graph.Task{{ID: "1", Title: "a", Spec: "s", Touches: []string{"a.txt"}, Status: graph.ReadyStatus}, {ID: "2", Title: "b", Spec: "s", Touches: []string{"b.txt"}, Status: graph.ReadyStatus}}
	if _, _, err := s.RegisterGoal(t.Context(), graph.Goal{Title: "g", Spec: "s"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	signals := screenSignals(t.Context(), project)
	events := openScreen(t, signals, project, "")
	if event := nextScreen(t, events); event.event != "base" {
		t.Fatal(event)
	}
	if _, err := s.StartRun(t.Context(), store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, graph.Event{Kind: graph.AttemptStarted})
	signals.hub.commit(filepath.Join(project, ".theora", "data", "core.sqlite3"), []string{"tasks"})
	batch := screenBatch(t, events)
	rows := screenFind(t, batch, "rows").data
	changed := rows["tasks"].([]any)
	if len(changed) != 1 || changed[0].(map[string]any)["id"] != "T-1" {
		t.Fatal(rows)
	}
	counts := rows["counts"].(map[string]any)
	// No live engine owns the open run in this fixture.
	if counts["running"] != float64(0) || counts["waiting"] != float64(1) || counts["ready"] != float64(1) {
		t.Fatal(rows)
	}
	if len(rows) != 3 {
		t.Fatal("unchanged data sent", rows)
	}
	signals.change(project, []string{"tasks"})
	for _, event := range screenBatch(t, events) {
		if event.event == "rows" {
			t.Fatal("unchanged rows", event)
		}
	}
}

func caseScreenBoardReuse(t *testing.T) {
	for _, tc := range []struct {
		name, kind, day            string
		tables                     []string
		judge, priorJudge, changed bool
		peer                       bool
	}{
		{name: "events without new rows", tables: []string{"events"}},
		{name: "unchanged repo", tables: []string{"repo"}},
		{name: "request", kind: "model_request", tables: []string{"events"}},
		{name: "response and usage", kind: "model_response", tables: []string{"events", "usage"}},
		{name: "tool call", kind: "tool_call", tables: []string{"events"}},
		{name: "tool result", kind: "tool_result", tables: []string{"events"}},
		{name: "usage only", tables: []string{"usage"}},
		{name: "PC usage unchanged", tables: []string{"usage.pc"}, peer: true},
		{name: "PC judge changed", tables: []string{"usage.pc"}, peer: true, judge: true, changed: true},
		{name: "unchanged judge", kind: "model_response", tables: []string{"events", "usage"}, priorJudge: true},
		{name: "another judge", tables: []string{"usage"}, priorJudge: true, judge: true, changed: true},
		{name: "note", kind: "note", tables: []string{"events"}, changed: true},
		{name: "note observed with usage", kind: "note", tables: []string{"usage"}, changed: true},
		{name: "judge without event", tables: []string{"usage"}, judge: true, changed: true},
		{name: "yesterday", kind: "model_request", tables: []string{"events"}, day: "day", changed: true},
		{name: "previous month", kind: "model_request", tables: []string{"events"}, day: "month", changed: true},
		{name: "base", changed: true},
		{name: "tasks", tables: []string{"tasks", "events"}, changed: true},
		{name: "goals", tables: []string{"goals"}, changed: true},
		{name: "runs", tables: []string{"runs"}, changed: true},
		{name: "login", tables: []string{"login"}, changed: true},
		{name: "engine", tables: []string{"run.state"}, changed: true},
		{name: "hidden inbox", tables: []string{"inbox.hidden"}, changed: true},
		{name: "projects", tables: []string{"projects"}, changed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			project, s := projectStore(t)
			seedTask(t, s)
			run := seedRun(t, s, "implement", 1)
			judgeStore := s
			if tc.peer {
				peer, ps := projectStore(t)
				writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: project}, {Path: peer}})
				judgeStore = ps
			}
			if tc.priorJudge {
				designOK(t, s.AddJudgeCall(t.Context(), store.JudgeCall{At: time.Now(), Purpose: "lessons", Provider: "typesafe", Input: new(int64(7))}))
			}
			registry := consoleProjectSources(project)
			signals := screenSignals(t.Context(), project)
			src, err := signals.screenSource(t.Context(), registry, registry.Sources[0])
			designOK(t, err)
			feed := newScreenFeed()
			t.Cleanup(func() { signals.screenRemove([]*screenSource{src}, feed) })
			_, err = src.base(t.Context(), feed)
			designOK(t, err)
			before := src.last.data["tasks"].([]consoleRow)[0]["title"]
			// No commit notice: only a board rebuild can observe this row change.
			db := compareDB(t, project)
			compareSQL(t, db, "UPDATE tasks SET title='Changed' WHERE goal_id='G-1' AND id='T-1'")
			now := time.Now().UTC()
			switch tc.day {
			case "day":
				src.last.boardDay = now.AddDate(0, 0, -1).Format("2006-01-02")
			case "month":
				src.last.boardDay = time.Date(now.Year(), now.Month(), 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
			}
			if tc.kind != "" {
				designOK(t, s.AppendEvent(t.Context(), run, tc.kind, `{}`, now))
			}
			if tc.judge {
				usd := .25
				designOK(t, judgeStore.AddJudgeCall(t.Context(), store.JudgeCall{At: now, Purpose: "lessons", Provider: "typesafe", Input: new(int64(13)), EstimatedUSD: &usd}))
			}
			designOK(t, src.rebuild(t.Context(), tc.tables, nil))
			want := before
			if tc.changed {
				want = "Changed"
			}
			compareEqual(t, src.last.data["tasks"].([]consoleRow)[0]["title"], want)
			if tc.kind != "" {
				compareEqual(t, src.last.seq, int64(1))
				messages, failed := feed.take()
				compareEqual(t, failed, false)
				found := false
				for _, message := range messages {
					found = found || message.event == "log"
				}
				compareEqual(t, found, true)
			}
		})
	}
}

func caseScreenRunHeaders(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		tables               []string
		event, running, full bool
	}{
		{"runs", []string{"runs"}, true, true, false},
		{"runs without events", []string{"runs"}, false, true, false},
		{"events", []string{"events"}, true, false, false},
		{"base", nil, false, true, true},
		{"empty table base", []string{}, false, true, true},
		{"unchanged", []string{"usage"}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			project, s := projectStore(t)
			seedTask(t, s)
			ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
			ending := seedRun(t, s, "implement", 1)
			progressing := seedRun(t, s, "gate", 1)
			eventRun := seedRun(t, s, "review", 1)
			outside := seedRun(t, s, "prepare", 1)
			for _, id := range []int64{eventRun, outside} {
				designOK(t, s.FinishRun(ctx, id, "succeeded", "", "", at))
			}
			registry := consoleProjectSources(project)
			signals := screenSignals(ctx, project)
			src, err := signals.screenSource(ctx, registry, registry.Sources[0])
			designOK(t, err)
			feed := newScreenFeed()
			t.Cleanup(func() { signals.screenRemove([]*screenSource{src}, feed) })
			_, err = src.base(ctx, feed)
			designOK(t, err)
			compareEqual(t, len(src.last.runs), 4)
			// Bypass Store notices and the finished-header invariant: only a re-read can see these values.
			db := compareDB(t, project)
			compareSQL(t, db, "UPDATE runs SET progress='outside' WHERE id=?", outside)
			compareSQL(t, db, "UPDATE runs SET progress='event header' WHERE id=?", eventRun)
			designOK(t, s.FinishRun(ctx, ending, "succeeded", "", "", at))
			designOK(t, s.SetRunProgress(ctx, progressing, "package progress"))
			fresh := seedRun(t, s, "merge", 1) // No event identifies this new header.
			if tc.event {
				designOK(t, s.AppendEvent(ctx, eventRun, "tool_result", `{}`, at))
			}
			designOK(t, src.rebuild(ctx, tc.tables, nil))
			got := map[int64]store.Run{}
			for _, run := range src.last.runs {
				got[run.ID] = run
			}
			wantOutside, wantEvent, wantStatus, wantProgress := "", "", "running", ""
			if tc.full {
				wantOutside = "outside"
			}
			if tc.full || tc.event {
				wantEvent = "event header"
			}
			if tc.running {
				wantStatus, wantProgress = "succeeded", "package progress"
			}
			compareEqual(t, got[outside].Progress, wantOutside)
			compareEqual(t, got[eventRun].Progress, wantEvent)
			compareEqual(t, got[ending].Status, wantStatus)
			compareEqual(t, got[progressing].Progress, wantProgress)
			wantCount := 4
			if tc.running || tc.event {
				wantCount++
				compareEqual(t, got[fresh].Status, "running")
			}
			compareEqual(t, len(got), wantCount)
		})
	}
}

func checkScreenListRead(t *testing.T) {
	project, s := seedListProject(t)
	want := listTaskMetadata(t, s)
	source := consoleProjectSources(project).Sources[0].ID
	signals := screenSignals(t.Context(), project)
	events := openScreen(t, signals, project, "")
	base := nextScreen(t, events)
	compareEqual(t, base.event, "base")
	view := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if _, exists := view["goal_tasks"]; exists {
		t.Fatal("base sent all Goal tasks", view)
	}
	for _, field := range []string{"tasks", "graph_tasks"} {
		if checkListTasks(t, view[field], want, source) == 0 {
			t.Fatal("missing base array", field)
		}
	}
	var search map[string]any
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-search?q=changed-body"), &search)
	compareEqual(t, len(search["matches"].([]any)), 0)
	spec := strings.Repeat("long body\n", 10000) + "body-only-needle changed-body"
	db := compareDB(t, project)
	compareSQL(t, db, "UPDATE tasks SET spec=? WHERE goal_id='G-1' AND id='T-1'", spec)
	signals.change(project, []string{"tasks"})
	batch := screenBatch(t, events)
	for _, message := range batch {
		if message.event == "rows" {
			t.Fatal("body-only change sent rows", message)
		}
	}
	tables := screenFind(t, batch, "tables").data
	compareEqual(t, tables["tables"], []any{"tasks"})
	checkListDetails(t, s, project, spec)
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-search?q=changed-body"), &search)
	compareEqual(t, len(search["matches"].([]any)), 1)
	compareSQL(t, db, "UPDATE tasks SET title='Changed' WHERE goal_id='G-1'")
	signals.change(project, []string{"tasks"})
	rows := screenFind(t, screenBatch(t, events), "rows").data
	want = listTaskMetadata(t, s)
	for _, field := range []string{"tasks", "graph_tasks"} {
		if checkListTasks(t, rows[field], want, source) == 0 {
			t.Fatal("missing rows array", field)
		}
	}
}

// Bases use the last URL; only their following metadata batches refresh it.
func TestScreenSourceRepoReuse(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	repo, err := gitops.CloneBoundary(filepath.Join(dir, "unused"))
	designOK(t, err)
	originGit(t, repo, "init", "-b", "main")
	originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "--allow-empty", "-m", "initial")
	originGit(t, repo, "remote", "add", "origin", "https://github.com/team/repo.git")
	originGit(t, repo, "config", "branch.main.remote", "origin")
	originGit(t, repo, "config", "branch.main.merge", "refs/heads/main")
	originGit(t, repo, "update-ref", "refs/remotes/origin/main", originGit(t, repo, "rev-parse", "HEAD"))
	goal := graph.Goal{ID: "G-1", Title: "title", Spec: "spec", Issue: 9}
	designOK(t, s.AddGoal(t.Context(), goal, []graph.Task{{GoalID: "G-1", ID: "T-1", Title: "task", Spec: "spec", Status: graph.ReadyStatus}}, nil))
	signals := screenSignals(t.Context(), dir)
	events := openScreen(t, signals, dir, "")
	base := awaitSignal(t, events)
	checkScreenRepoURL(t, base, "")
	first := screenFind(t, screenRawBatch(t, events), "rows")
	compareEqual(t, first.data["project"].(map[string]any)["repo"], "https://github.com/team/repo")
	originGit(t, repo, "remote", "set-url", "origin", "https://github.com/team/changed.git")
	// A board rebuild in an ordinary batch still uses the last connection's URL.
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE goals SET title='Changed' WHERE id='G-1'")
	signals.change(dir, []string{"goals"})
	rows := screenFind(t, screenBatch(t, events), "rows")
	compareEqual(t, rows.data["goals"].([]any)[0].(map[string]any)["title"], "Changed")
	compareEqual(t, rows.data["project"], nil)
	again := openScreen(t, signals, dir, "")
	checkScreenRepoURL(t, awaitSignal(t, again), "https://github.com/team/repo")
	second := screenFind(t, screenRawBatch(t, again), "rows")
	compareEqual(t, second.data["project"].(map[string]any)["repo"], "https://github.com/team/changed")
	signals.mu.Lock()
	src := signals.screens[consoleProjectSources(dir).Sources[0].ID]
	signals.mu.Unlock()
	designOK(t, src.lockRead(t.Context()))
	src.source.Name = "Renamed source"
	<-src.read
	signals.change(dir, []string{"projects"})
	renamed := screenFind(t, screenBatch(t, again), "rows")
	compareEqual(t, renamed.data["project"].(map[string]any)["name"], "Renamed source")
}

func checkScreenRepoURL(t *testing.T, base screenWire, want string) {
	t.Helper()
	view := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	compareEqual(t, view["project"].(map[string]any)["repo"], want)
	goals := view["goals"].([]any)
	compareEqual(t, len(goals), 1)
	if _, exists := goals[0].(map[string]any)["issue_url"]; exists {
		t.Fatal("Goal sent redundant issue URL", goals)
	}
}

// Most contracts start mutations after the connection's post-base metadata batch.
func nextScreen(t *testing.T, events <-chan screenWire) screenWire {
	t.Helper()
	event := awaitSignal(t, events)
	if event.event == "" {
		t.Fatal("screen stream closed")
	}
	if event.event == "base" {
		for range event.data["sources"].([]any) {
			batch := screenRawBatch(t, events)
			compareEqual(t, screenFind(t, batch, "tables").data["tables"], []any{"repo"})
		}
	}
	return event
}

func openScreen(t *testing.T, s *consoleSignals, project, query string) <-chan screenWire {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.projectStream(w, r, project) }))
	ctx, cancel := context.WithCancel(contractContext(t))
	t.Cleanup(func() { cancel(); server.Close() })
	request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	t.Cleanup(func() { cancel(); response.Body.Close() })
	events := make(chan screenWire, 100)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 4096), 8<<20)
		message := screenWire{}
		for scanner.Scan() {
			text := scanner.Text()
			switch {
			case strings.HasPrefix(text, "event: "):
				message.event = strings.TrimPrefix(text, "event: ")
			case strings.HasPrefix(text, "data: "):
				message.raw = strings.TrimPrefix(text, "data: ")
				if err := json.Unmarshal([]byte(message.raw), &message.data); err != nil {
					t.Error(err)
					return
				}
			case text == "" && message.event != "":
				select {
				case events <- message:
				case <-ctx.Done():
					return
				}
				message = screenWire{}
			}
		}
	}()
	return events
}

func screenBatch(t *testing.T, events <-chan screenWire) []screenWire {
	t.Helper()
	for {
		batch := screenRawBatch(t, events)
		tables := screenFind(t, batch, "tables").data["tables"]
		if !reflect.DeepEqual(tables, []any{"repo"}) {
			return batch
		}
	}
}

func screenRawBatch(t *testing.T, events <-chan screenWire) []screenWire {
	t.Helper()
	batch := []screenWire{}
	for {
		event := nextScreen(t, events)
		if event.event == "tables" {
			return append(batch, event)
		}
		if event.event != "changed" && event.event != "engine" {
			batch = append(batch, event)
		}
	}
}

func screenFind(t *testing.T, batch []screenWire, kind string) screenWire {
	for _, event := range batch {
		if event.event == kind {
			return event
		}
	}
	t.Fatalf("missing %s in %+v", kind, batch)
	return screenWire{}
}

func screenSignals(ctx context.Context, project string) *consoleSignals {
	s := newConsoleSignals(ctx)
	s.hub = &changeHub{project: project, signals: s, sources: consoleProjectSources(project)}
	return s
}

type screenWire struct {
	event, raw string
	data       consoleRow
}

func caseScreenProjectEngine(t *testing.T) {
	testHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	signals := screenSignals(t.Context(), a)
	id := consoleProjectSources(a).Sources[1].ID
	events := openScreen(t, signals, a, "?project="+id)
	base := nextScreen(t, events)
	foreign := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if foreign["engine"].(map[string]any)["state"] != "stopped" {
		t.Fatal(base)
	}
	currentEvents := openScreen(t, signals, a, "")
	nextScreen(t, currentEvents)
	readyConsoleExecution(t, b)
	root, err := engineRoot()
	designOK(t, err)
	signals.change(root, []string{"run.state"})
	changed := screenFind(t, screenBatch(t, events), "rows")
	if changed.data["source"] != id || changed.data["engine"].(map[string]any)["state"] != "running" {
		t.Fatal(changed)
	}
	current := screenFind(t, screenBatch(t, currentEvents), "rows")
	if current.data["engine"].(map[string]any)["state"] != "running" {
		t.Fatal(current)
	}
	signals.hub.commit(filepath.Join(root, ".theora", "data", "core.sqlite3"), []string{"quotas"})
	for _, stream := range []<-chan screenWire{events, currentEvents} {
		if change := screenFind(t, screenBatch(t, stream), "tables"); change.data["tables"].([]any)[0] != "quotas" {
			t.Fatal("home quota observation did not reach every project", change)
		}
	}
}

func caseScreenEngineFailure(t *testing.T) {
	testHome(t)
	a, _ := projectStore(t)
	b, sb := projectStore(t)
	c, sc := projectStore(t)
	seedTask(t, sb)
	seedTask(t, sc)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: c}})
	signals := screenSignals(t.Context(), a)
	sources := consoleProjectSources(a).Sources
	bid, cid := sources[1].ID, sources[2].ID
	events := openScreen(t, signals, a, "?project="+bid+","+cid)
	base := nextScreen(t, events)
	if len(base.data["sources"].([]any)) != 2 {
		t.Fatal(base)
	}
	path := filepath.Join(b, ".theora", "data", "run.state")
	writeTestFile(t, path, "invalid")
	if _, err := sb.UpdateGoal(t.Context(), []byte(`{"id":"G-1","update":[{"id":"T-1","title":"B changed while engine unreadable"}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	signals.change(b, []string{"run.state", "tasks"})
	changed := screenFind(t, screenBatch(t, events), "rows").data
	engine := changed["engine"].(map[string]any)
	if changed["source"] != bid || engine["error"] == nil || engine["state"] != nil || engine["ui_page"] != consolePageHash {
		t.Fatal(changed)
	}
	tasks := changed["tasks"].([]any)
	if tasks[0].(map[string]any)["title"] != "B changed while engine unreadable" {
		t.Fatal(tasks)
	}
	again := nextScreen(t, openScreen(t, signals, a, "?project="+bid+","+cid))
	checkScreenEngineBase(t, again, bid)
	if _, err := sc.UpdateGoal(t.Context(), []byte(`{"id":"G-1","update":[{"id":"T-1","title":"C still updates"}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	signals.change(c, []string{"tasks"})
	changed = screenFind(t, screenBatch(t, events), "rows").data
	if changed["source"] != cid || changed["tasks"].([]any)[0].(map[string]any)["title"] != "C still updates" {
		t.Fatal(changed)
	}
	writeTestFile(t, path, "{}")
	signals.change(b, []string{"run.state"})
	changed = screenFind(t, screenBatch(t, events), "rows").data
	engine = changed["engine"].(map[string]any)
	if changed["source"] != bid || engine["error"] != nil || engine["state"] != "stopped" {
		t.Fatal(changed)
	}
}

func checkScreenEngineBase(t *testing.T, base screenWire, bid string) {
	sources := base.data["sources"].([]any)
	if len(sources) != 2 {
		t.Fatal(base)
	}
	for _, item := range sources {
		source := item.(map[string]any)
		view := source["snapshot"].(map[string]any)
		if len(view["tasks"].([]any)) != 1 {
			t.Fatal(source)
		}
		engine := view["engine"].(map[string]any)
		if (engine["error"] != nil) != (source["project"] == bid) {
			t.Fatal(source)
		}
	}
}
