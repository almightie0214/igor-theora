package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseConsoleProjectData(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedProjectBoard(t, s, i+1)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Prefix: "OT"}})

	writeTestFile(t, filepath.Join(b, ".theora", "data", "run.state"), "invalid")
	writeTestFile(t, projectConfigPath(b), "invalid")
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.state"), `{"auth_paused":{"provider":"codex"}}`)
	before := consoleGet(t, sa, a, "/api/snapshot")
	var d struct {
		consoleProjectData
		Engine, Control, Inbox, Judge json.RawMessage
	}
	raw := consoleGet(t, sa, a, "/api/projects")
	decodeProjectJSON(t, raw, &d)
	compareEqual(t, []any{d.Partial, len(d.Projects)}, []any{false, 2})
	compareEqual(t, []json.RawMessage{d.Engine, d.Control, d.Inbox, d.Judge}, []json.RawMessage{nil, nil, nil, nil})
	checkProjectListShape(t, raw)
	checkProjectBoardSources(t, sa, a, d.Projects)
	checkProjectBoardFilter(t, sa, a, d.Projects[1].ID)
	checkProjectClosedDone(t, sa, a)
	compareEqual(t, consoleGet(t, sa, a, "/api/snapshot"), before)
	checkProjectBoardUnpaged(t, sa, a)
	checkProjectDataFailures(t, home, a, b, sa)
	t.Run("GoalPrefix", checkProjectDonePrefix)
	t.Run("IssueCloseNumber", checkProjectIssueNumber)
	t.Run("HistoryCompletionRead", checkHistoryCompletionRead)
	t.Run("HistoryCompletionSummary", checkHistoryCompletionSummary)
	t.Run("ActiveHumanQuestions", checkProjectHumanQuestions)
	t.Run("PendingInputs", checkProjectPendingInputs)
	t.Run("Search", checkConsoleSearch)
	t.Run("FinishedHeads", checkProjectFinishedDone)
}

func checkProjectPendingInputs(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	designOK(t, s.Tell(t.Context(), ref, "answer <untranslated>", "human"))
	designOK(t, s.Tell(t.Context(), ref, "next instruction", "human"))
	_, err := s.SelectExecution(t.Context(), store.ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-1"})
	designOK(t, err)
	id := seedRun(t, s, "implement", 1)
	for _, delivered := range []bool{false, true} {
		var detail consoleRow
		decodeProjectJSON(t, consoleGet(t, s, project, "/api/task/G-1/T-1"), &detail)
		inputs := detail["pending_inputs"].([]any)
		want := 2
		if delivered {
			want = 0
		}
		compareEqual(t, len(inputs), want)
		ids := []int64{}
		for i, raw := range inputs {
			input := raw.(map[string]any)
			kind, body, q := "human_answer", "answer <untranslated>", float64(question)
			if i == 1 {
				kind, body, q = "tell", "next instruction", 0
			}
			compareEqual(t, []any{input["kind"], input["question"], input["body"]}, []any{kind, q, body})
			_, err := time.Parse(time.RFC3339, input["at"].(string))
			designOK(t, err)
			ids = append(ids, int64(input["id"].(float64)))
		}
		for _, path := range []string{"/api/snapshot", "/api/project-search?q=task"} {
			var data struct{ Tasks, Matches []consoleRow }
			decodeProjectJSON(t, consoleGet(t, s, project, path), &data)
			rows := append(data.Tasks, data.Matches...)
			compareEqual(t, len(rows), 1)
			pending := rows[0]["pending_inputs"].([]any)
			compareEqual(t, len(pending), want)
			for i, raw := range pending {
				input := raw.(map[string]any)
				for _, omitted := range []string{"body", "source_turn", "source"} {
					_, present := input[omitted]
					compareEqual(t, present, false)
				}
				for _, field := range []string{"id", "kind", "question", "at"} {
					compareEqual(t, input[field], inputs[i].(map[string]any)[field])
				}
			}
		}
		if !delivered {
			designOK(t, s.AppendTaskRequest(t.Context(), id, `{"Items":[]}`, ids, time.Now()))
		}
	}
	checkProjectChatPendingInput(t)
}

func checkProjectChatPendingInput(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ref := seedTask(t, s)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	chat, _, err := s.CompleteTaskQuestion(t.Context(), ref, question, "", "sandbox", "question display", at)
	designOK(t, err)
	turn, err := s.AcceptDesignTurn(t.Context(), chat, store.DesignTurnInput{Text: "human original"}, at)
	designOK(t, err)
	run, err := s.StartRun(t.Context(), store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(t.Context(), chat, turn.ID, turn.EditVersion, run, at)
	designOK(t, err)
	meta := store.DesignTurnMeta{TaskAnswers: []store.TaskAnswer{{Question: question, Text: "designer interp"}}}
	designOK(t, s.AnswerDesignTurnThen(t.Context(), turn.ID, run, "accepted", meta, at, nil))

	var detail consoleRow
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/task/G-1/T-1"), &detail)
	input := detail["pending_inputs"].([]any)[0].(map[string]any)
	compareEqual(t, []any{input["body"], input["source_turn"]}, []any{"designer interp", float64(turn.ID)})
	entries := input["source"].(map[string]any)["entries"].([]any)
	compareEqual(t, len(entries), 3)
	compareEqual(t, entries[1].(map[string]any)["text"], "human original")

	for _, path := range []string{"/api/snapshot", "/api/project-search?q=task"} {
		var data struct{ Tasks, Matches []consoleRow }
		decodeProjectJSON(t, consoleGet(t, s, project, path), &data)
		rows := append(data.Tasks, data.Matches...)
		board := rows[0]["pending_inputs"].([]any)[0].(map[string]any)
		for _, omitted := range []string{"body", "source_turn", "source"} {
			_, present := board[omitted]
			compareEqual(t, present, false)
		}
	}
}

func checkProjectHumanQuestions(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	questions := consoleHumanScope(t, sa, a)
	foreign := consoleHumanScope(t, sb, b)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	designOK(t, sa.Tell(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "first answer", "human"))
	sources := consoleProjectSources(a).Sources
	for growth := range 2 {
		if growth > 0 {
			consoleHumanNoise(t, sa)
		}
		var snapshot consoleData
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/snapshot"), &snapshot)
		compareEqual(t, snapshot.Project["id"], sources[0].ID)
		checkProjectHumanRows(t, snapshot.Tasks, "", []int64{questions[1]})
		var search struct{ Matches []consoleRow }
		for i, want := range [][]int64{{questions[1]}, foreign[:2]} {
			decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-search?q="+url.QueryEscape(sources[i].Name)+"&project="+sources[i].ID), &search)
			checkProjectHumanRows(t, search.Matches, sources[i].ID, want)
		}
		var projects consoleProjectData
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &projects)
		compareEqual(t, projects.Partial, false)
		compareEqual(t, len(projects.Projects), 2)
		for i, project := range projects.Projects {
			compareEqual(t, []any{project.ID, project.Error}, []any{sources[i].ID, ""})
		}
	}
}

func checkProjectHumanRows(t *testing.T, rows []consoleRow, source string, want []int64) {
	found, empty := false, false
	for _, row := range rows {
		if source != "" && row["project"] != source {
			continue
		}
		questions := row["human_questions"].([]any)
		if row["goal"] == "G-1" && row["id"] == "T-1" {
			found = true
			compareEqual(t, len(questions), len(want))
			for i, seq := range want {
				question := questions[i].(map[string]any)
				compareEqual(t, []any{question["seq"], question["summary"], question["instruction"], question["reason"]}, []any{float64(seq), "choose path", "select this", "human only"})
			}
		}
		if row["goal"] == "G-2" && row["id"] == "T-4" {
			empty = true
			compareEqual(t, len(questions), 0)
			compareEqual(t, row["status"], "ready")
		}
	}
	compareEqual(t, []bool{found, empty}, []bool{true, true})
}

func checkProjectDonePrefix(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		prefix, label string
	}{
		{"", "G-1 | Title"},
		{"IT", "IT-1 | Title"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			home := projectHome(t)
			project, s := projectStore(t)
			other, _ := projectStore(t)
			entries := []projectEntry{{Name: "other", Path: other, Prefix: "OT"}}
			if tc.prefix != "" {
				entries = append(entries, projectEntry{Name: "target", Path: project, Prefix: tc.prefix})
			}
			writeConsoleSourceRegistry(t, home, entries)
			_, _, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "Title", Spec: "s"}, []graph.Task{{Title: "Task", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, nil)
			compareEqual(t, err, nil)
			finishProjectTask(t, s, "G-1", "T-1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			var done struct {
				Options []consoleRow `json:"goal_options"`
			}
			decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done"), &done)
			compareEqual(t, len(done.Options), 1)
			compareEqual(t, done.Options[0]["label"], tc.label)
		})
	}
}

func checkProjectIssueNumber(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "target", Path: a, Prefix: "IT"}, {Name: "other", Path: b, Prefix: "OT"}})
	ctx := contractContext(t)
	at := time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
	for _, s := range []*store.Store{sa, sb} {
		ref := seedTask(t, s)
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		run := seedRun(t, s, "merge", 1)
		if s == sa {
			written, err := s.SetGoalIssueIfMissing(ctx, "G-1", 7)
			compareEqual(t, []any{written, err}, []any{true, nil})
			compareEqual(t, s.SetIssueClosed(ctx, "G-1", -1), nil)
		}
		compareEqual(t, s.FinishRun(ctx, run, "succeeded", "", "", at), nil)
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	}
	checkProjectIssueWarning(t, sa, a, 7)
	compareEqual(t, sa.SetIssueClosed(ctx, "G-1", 1), nil)
	checkProjectIssueWarning(t, sa, a, 0)
}

func checkProjectIssueWarning(t *testing.T, sa *store.Store, a string, number int) {
	for _, tc := range []struct {
		path  string
		count int
	}{{"/api/snapshot", 0}, {"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=1", 1}} {
		var data struct {
			Goals []consoleRow
		}
		decodeProjectJSON(t, consoleGet(t, sa, a, tc.path), &data)
		count := 0
		for _, goal := range data.Goals {
			if goal["id"] != "G-1" {
				continue
			}
			want := float64(number)
			if goal["project_name"] == "other" {
				want = 0
			}
			compareEqual(t, goal["issue_close_failed"], want)
			count++
		}
		compareEqual(t, count, tc.count)
	}
}

func checkProjectBoardFilter(t *testing.T, sa *store.Store, a, id string) {
	var filtered struct{ Matches []consoleRow }
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-search?project="+id+"&q=needle-board"), &filtered)
	compareEqual(t, len(filtered.Matches), 1)
	compareEqual(t, []any{filtered.Matches[0]["project"], filtered.Matches[0]["goal"], filtered.Matches[0]["before"]}, []any{id, "G-2", []any{"G-1/T-1"}})
}

func checkProjectBoardSources(t *testing.T, s *store.Store, project string, sources []consoleProjectSource) {
	for _, source := range sources {
		compareEqual(t, source.Error, "")
		var board struct {
			Goals     []consoleRow
			Execution map[string]consoleRow
		}
		raw := consoleGet(t, s, project, "/api/project-board?project="+source.ID)
		decodeProjectJSON(t, raw, &board)
		var fields map[string]json.RawMessage
		decodeProjectJSON(t, raw, &fields)
		compareEqual(t, len(fields), 2)
		compareEqual(t, []any{fields["goals"] != nil, fields["execution"] != nil, len(board.Goals), len(board.Execution), board.Execution[source.ID]["available"]}, []any{true, true, 1, 1, true})
		checkProjectGoalOrigins(t, board.Goals, source.ID)
		compareEqual(t, board.Goals[0]["id"], "G-2")
		checkProjectFinishedHeads(t, s, project, source.ID)
	}
	var snapshot consoleData
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/snapshot"), &snapshot)
	compareEqual(t, snapshot.Counts, map[string]int{"ready": 1, "pending": 1, "blocked": 0, "running": 0, "done": 2})
	compareEqual(t, []any{snapshot.Tasks[0]["goal"], snapshot.Tasks[0]["id"], snapshot.Tasks[0]["depth"]}, []any{"G-2", "T-2", float64(1)})
	compareEqual(t, len(snapshot.GraphTasks), 2)
	graphKeys := map[string]bool{}
	for _, row := range snapshot.GraphTasks {
		graphKeys[row["goal"].(string)+"/"+row["id"].(string)] = true
	}
	compareEqual(t, graphKeys, map[string]bool{"G-1/T-1": true, "G-2/T-3": true})
}

func checkProjectFinishedDone(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	_, _, err := s.RegisterGoal(t.Context(), graph.Goal{Title: "Finished", Summary: "Finished summary", Spec: "s"}, []graph.Task{{Title: "t", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, nil)
	designOK(t, err)
	finishProjectTask(t, s, "G-1", "T-1", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	source := consoleProjectSources(project).Sources[0].ID
	for _, suffix := range []string{"", "&finished=1", "&finished=1&summary=1"} {
		var data consoleProjectData
		decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-board?project="+source+suffix), &data)
		if suffix == "" {
			compareEqual(t, len(data.Goals), 0)
			continue
		}
		compareEqual(t, len(data.Goals), 1)
		compareEqual(t, []any{data.Goals[0]["id"], data.Goals[0]["status"]}, []any{"G-1", "done"})
		_, summary := data.Goals[0]["summary"]
		compareEqual(t, summary, strings.Contains(suffix, "summary"))
	}
}

func checkProjectFinishedHeads(t *testing.T, s *store.Store, project, source string) {
	for _, summary := range []bool{false, true} {
		query := "/api/project-board?project=" + source + "&finished=1"
		if summary {
			query += "&summary=1"
		}
		var data map[string]json.RawMessage
		decodeProjectJSON(t, consoleGet(t, s, project, query), &data)
		compareEqual(t, len(data), 1)
		var goals []consoleRow
		compareEqual(t, json.Unmarshal(data["goals"], &goals), nil)
		compareEqual(t, len(goals), 2)
		seen := map[string]bool{}
		for _, goal := range goals {
			id := goal["id"].(string)
			seen[id] = true
			compareEqual(t, goal["project"], source)
			compareEqual(t, goal["status"], "closed")
			_, present := goal["summary"]
			compareEqual(t, present, summary)
			if summary {
				compareEqual(t, goal["summary"], "Summary "+id)
			}
		}
		compareEqual(t, seen, map[string]bool{"G-1": true, "G-3": true})
	}
	for _, pair := range [][2]string{{"G-2", "T-2"}, {"G-3", "T-5"}} {
		var task consoleRow
		decodeProjectJSON(t, consoleGet(t, s, project, "/api/task/"+pair[0]+"/"+pair[1]+"?project="+source), &task)
		compareEqual(t, task["brief"], nil)
		compareEqual(t, task["goal_summary"], "Summary "+pair[0])
	}
}

func checkProjectListShape(t *testing.T, raw string) {
	var fields map[string]any
	decodeProjectJSON(t, raw, &fields)
	compareEqual(t, len(fields), 5)
	for _, key := range []string{"projects", "execution", "engines", "partial", "registry_error"} {
		_, found := fields[key]
		compareEqual(t, found, true)
	}
	for _, item := range fields["projects"].([]any) {
		_, found := item.(map[string]any)["counts"]
		compareEqual(t, found, false)
	}
}

func checkProjectBoardUnpaged(t *testing.T, s *store.Store, project string) {
	tasks := []graph.Task{}
	for i := 0; i < 60; i++ {
		tasks = append(tasks, graph.Task{ID: fmt.Sprint(i + 1), Title: "unpaged", Spec: "s", Touches: []string{fmt.Sprintf("t%02d.txt", i)}, Status: graph.ReadyStatus})
	}
	created, _, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "Large", Spec: "s"}, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot consoleData
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/snapshot"), &snapshot)
	count := 0
	for _, row := range snapshot.Tasks {
		if row["goal"] == created.ID && row["title"] == "unpaged" {
			count++
		}
	}
	compareEqual(t, count, 60)
	var search struct{ Matches []consoleRow }
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-search?q=unpaged"), &search)
	compareEqual(t, len(search.Matches), 60)
	if _, err := s.CloseGoal(context.Background(), created.ID, "fixture complete", "human"); err != nil {
		t.Fatal(err)
	}
}

func checkProjectClosedDone(t *testing.T, sa *store.Store, a string) {
	var done struct {
		Rows    []consoleRow
		Total   int
		Partial bool
		Options []consoleRow `json:"goal_options"`
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks&q=closed"), &done)
	compareEqual(t, []any{done.Total, len(done.Rows), done.Partial}, []any{2, 2, false})
	for _, row := range done.Rows {
		compareEqual(t, []any{row["closed"], row["attempt"], row["merged_commit"]}, []any{true, float64(1), "commit"})
	}
	compareEqual(t, []any{len(done.Options), done.Options[0]["count"], done.Options[0]["label"]}, []any{2, float64(1), "G-3 | Same Goal"})
	source := done.Rows[0]["project"].(string)
	for _, tc := range []struct {
		query          string
		total, options int
	}{
		{"goal=" + source + "/G-2&goal=" + source + "/G-3", 2, 4},
		{"goal=" + source + "/G-3&goal=" + source + "/G-3", 1, 4},
		{"goal=" + source + "/G-3&q=finished", 0, 2},
		{"goal=" + source + "/G-99", 0, 4},
		{"goal=" + source + "/G-2&project=" + source, 1, 2},
	} {
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks&"+tc.query), &done)
		compareEqual(t, []any{tc.query, done.Total, len(done.Rows), len(done.Options)}, []any{tc.query, tc.total, tc.total, tc.options})
		for _, row := range done.Rows {
			compareEqual(t, row["project"], source)
		}
	}
}

func checkProjectDataFailures(t *testing.T, home, a, b string, sa *store.Store) {
	missing := filepath.Join(t.TempDir(), "missing")
	compareEqual(t, os.Mkdir(missing, 0700), nil)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: missing}})
	var list consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	compareEqual(t, []any{list.Partial, len(list.Projects), list.Projects[2].Error != ""}, []any{true, 3, true})
	checkProjectPartialDone(t, a, sa)
	checkProjectProjectionFailure(t, home, a, b, sa)
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	compareEqual(t, []any{list.Partial, list.RegistryError != "", len(list.Projects)}, []any{true, true, 1})
	checkProjectQueryErrors(t, a, b, sa)
}

func checkProjectGoalOrigins(t *testing.T, goals []consoleRow, id string) {
	count := 0
	for _, goal := range goals {
		if goal["project"] == id {
			count++
			if goal["title"] != "Same Goal" {
				t.Fatal(goal)
			}
		}
	}
	if count != 1 {
		t.Fatalf("Goal provenance %s: %d", id, count)
	}
}

func checkProjectPartialDone(t *testing.T, a string, sa *store.Store) {
	var done struct {
		Partial bool
		Total   int
		Rows    []consoleRow
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks"), &done)
	compareEqual(t, []any{done.Partial, done.Total, len(done.Rows)}, []any{true, 4, 4})
	source, all := done.Rows[0]["project"].(string), []consoleRow{}
	for i := 0; i < 115; i++ {
		seq := min(i, 60) + 1
		all = append(all, consoleRow{"project": source, "project_name": "Source", "goal": fmt.Sprintf("g%02d", seq-1), "goal_title": "Title", "goal_seq": seq, "seq": i + 1, "title": "Task", "attempt": 1, "updated_at": "2026-01-01T00:00:00Z"})
	}
	for _, tc := range []struct {
		view               string
		page, total, count int
		selected           []string
	}{
		{"tasks", 2, 55, 5, []string{source + "/g60"}},
		{"goals", 1, 2, 2, []string{source + "/g60", source + "/g59"}},
		{"goals", 2, 61, 11, nil},
	} {
		page := consoleProjectDonePage(consoleProjectData{Done: all}, url.Values{"view": {tc.view}, "page": {fmt.Sprint(tc.page)}, "sort": {"goal"}, "goal": tc.selected})
		items := page["rows"].([]consoleRow)
		if tc.view == "goals" {
			items = page["groups"].([]consoleRow)
		}
		options := page["goal_options"].([]consoleRow)
		compareEqual(t, []any{page["total"], len(items), len(options), options[60]["count"]}, []any{tc.total, tc.count, 61, 55})
		if tc.view == "goals" && len(tc.selected) > 0 {
			compareEqual(t, []any{items[0]["goal"], items[1]["count"], len(items[1]["rows"].([]consoleRow))}, []any{"g59", 55, 55})
		}
	}
}

func checkProjectProjectionFailure(t *testing.T, home, a, b string, sa *store.Store) {
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sources := consoleProjectSources(a).Sources
	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	_, err = db.Exec("UPDATE tasks SET touches='invalid' WHERE goal_id='G-2' AND id='T-2'")
	compareEqual(t, err, nil)
	compareEqual(t, db.Close(), nil)
	var list consoleProjectData
	raw := consoleGet(t, sa, a, "/api/projects")
	decodeProjectJSON(t, raw, &list)
	checkProjectListShape(t, raw)
	compareEqual(t, []any{list.Partial, len(list.Projects), list.Projects[1].Error, len(list.Execution), len(list.Engines)}, []any{false, 2, "", 2, 2})
	var board consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board?project="+sources[0].ID), &board)
	compareEqual(t, len(board.Goals), 1)
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	bad := decisionRequest(h, "GET", "/api/project-board?project="+sources[1].ID, "localhost:1234", nil)
	compareEqual(t, bad.Code, 500)
	compareEqual(t, strings.Contains(bad.Body.String(), "touches"), true)
	for i, source := range sources {
		data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?q=needle-board&project="+source.ID, "localhost:1234", nil))
		compareEqual(t, data["partial"], i == 1)
		compareEqual(t, len(data["matches"].([]any)), 1-i)
		projects := data["projects"].([]any)
		compareEqual(t, projects[1].(map[string]any)["error"] != nil, i == 1)
		var done historyPage
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks&project="+source.ID), &done)
		compareEqual(t, []any{done.Partial, done.Total}, []any{i == 1, (1 - i) * 2})
	}
}

func checkProjectQueryErrors(t *testing.T, a, b string, sa *store.Store) {
	for _, path := range []string{
		"/api/project-board", "/api/project-board?project=",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&q=needle",
		"/api/project-board?project=" + url.QueryEscape(b),
		"/api/project-board?q=a&q=b", "/api/project-board?other=x", "/api/project-board?page=1",
		"/api/project-done?page=0", "/api/project-done?page=x", "/api/project-done?sort=bad",
		"/api/project-board?goal=source/g", "/api/project-done?goal=", "/api/project-done?goal=g",
		"/api/project-done?goal=/g", "/api/project-done?goal=source/", "/api/project-done?goal=source/g/x",
		"/api/project-done?goal=source/g&goal=bad", "/api/project-done?q=a&q=b",
		"/api/project-done?project=unknown", "/api/projects?project=a&project=b",
		"/api/project-board?q=%zz", "/api/project-done?page=9999999999999999999999999",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&summary=1",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=0",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=1&finished=1",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=1&summary=0",
		"/api/project-board?project=" + consoleProjectSources(a).Sources[0].ID + "&finished=1&summary=1&summary=1",
	} {
		r := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, r)
		compareEqual(t, []any{path, out.Code}, []any{path, 400})
	}
}

func decodeProjectJSON(t *testing.T, text string, target any) {
	compareEqual(t, json.Unmarshal([]byte(text), target), nil)
}

func finishProjectTask(t *testing.T, s *store.Store, goal, id string, at time.Time) {
	ref := graph.TaskRef{GoalID: goal, ID: id}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		task, err := s.Task(context.Background(), ref)
		compareEqual(t, err, nil)
		tr, err := graph.Next(task, event)
		compareEqual(t, err, nil)
		compareEqual(t, s.ApplyTransition(context.Background(), ref, tr, at), nil)
	}
}

func seedProjectBoard(t *testing.T, s *store.Store, variant int) {
	ctx := context.Background()
	for i, name := range []string{"old", "g", "closed"} {
		goalID := fmt.Sprintf("G-%d", i+1)
		tasks := []graph.Task{{ID: "1", Title: "Task", Spec: "spec", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}
		var edges []graph.Edge
		if name == "g" {
			tasks[0].Title = "Same Task needle-board"
			tasks = append(tasks, graph.Task{ID: "2", Title: "finished", Spec: "spec", Touches: []string{"d.txt"}, Status: graph.ReadyStatus})
			edges = []graph.Edge{{FromGoal: "G-1", From: "T-1", To: "1"}}
			if variant == 2 {
				tasks[0].Status = graph.Pending
			}
		}
		if name == "closed" {
			tasks[0].Title = "closed task"
			tasks = append(tasks, graph.Task{ID: "2", Title: "remaining", Spec: "spec", Touches: []string{"l.txt"}, Status: graph.ReadyStatus})
		}
		created, createdTasks, err := s.RegisterGoal(ctx, graph.Goal{Title: "Same Goal", Summary: "Summary " + goalID, Spec: "spec"}, tasks, edges)
		compareEqual(t, err, nil)
		compareEqual(t, created.ID, goalID)
		if name != "old" {
			taskID := createdTasks[0].ID
			if name == "g" {
				taskID = createdTasks[1].ID
			}
			finishProjectTask(t, s, created.ID, taskID, time.Date(2026, 1, variant, 10, 0, 0, 0, time.UTC))
		}
	}
	_, err := s.CloseGoal(ctx, "G-1", "closed source", "human")
	compareEqual(t, err, nil)
	_, err = s.CloseGoal(ctx, "G-3", "remaining work", "human")
	compareEqual(t, err, nil)
}
