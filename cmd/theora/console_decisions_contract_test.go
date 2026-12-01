package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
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

type decisionReadIDs struct {
	current, other, broken string
}

func TestConsoleDecisionRead(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	bad := decisionReadSchemaProject(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: bad}})
	left := decisionReadSeed(t, sa, a, "alpha boundary")
	right := decisionReadSeed(t, sb, b, "beta boundary")
	if left.Seq != right.Seq {
		t.Fatalf("same setup produced different decision numbers: %d %d", left.Seq, right.Seq)
	}
	ids := decisionReadSources(t, a)
	ln, hit := decisionReadEngine(t)
	defer ln.Close()
	h := uiHandler(sa, a, "127.0.0.1:1234", ln.Addr().String())
	seq := strconv.FormatInt(left.Seq, 10)
	beforeA, beforeB := decisionSourceText(t, a), decisionSourceText(t, b)
	beforeBad := decisionSchemaNames(t, bad)
	decisionReadUnchanged(t, h, sa, a, ids.current, seq)
	decisionReadUnchanged(t, h, sb, b, ids.other, seq)
	decisionReadIdentity(t, h, ids, seq)
	decisionReadRejects(t, h, ids, seq)
	decisionReadEngineQuiet(t, hit)
	if decisionSourceText(t, a) != beforeA || decisionSourceText(t, b) != beforeB {
		t.Fatal("decision read changed source rows or task state")
	}
	decisionReadHistory(t, h, sa, sb, a, b, ids, left, right)
	decisionReadOtherEvent(t, h, sa, a, ids.current)
	decisionReadBroken(t, h, sa, a, ids.current)
	decisionReadSchema(t, h, ids.broken, beforeBad, bad)
	decisionReadEngineQuiet(t, hit)
}

func decisionReadSeed(t *testing.T, s *store.Store, project, situation string) store.Decision {
	ref := seedTask(t, s)
	run := seedRun(t, s, "implement", 1)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	d, err := s.RecordDecision(context.Background(), store.Decision{
		RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "call",
		Situation: situation, Choice: "picked", Reason: "because https://evil.example/design/9",
		Paths: []string{"cmd/theora/console_decisions.go"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	question := consoleHumanQuestion(t, s, ref)
	chat, turn, err := s.CompleteTaskQuestion(t.Context(), ref, question, "", "kept question", at)
	designOK(t, err)
	open, err := s.HumanQuestions(t.Context(), ref)
	designOK(t, err)
	if len(open) != 1 || open[0].Seq != question || open[0].Display != "kept question" {
		t.Fatal("fixture must have a current unanswered human question", open)
	}
	room, turns, err := s.DesignChat(t.Context(), chat)
	designOK(t, err)
	if room.GoalID != ref.GoalID || len(turns) != 1 {
		t.Fatal("fixture must have a goal room and question turn", room, turns)
	}
	if turns[0].ID != turn || turns[0].TaskQuestionSeq != question || !turns[0].Unread || turns[0].Answer != "kept question" {
		t.Fatal("fixture must have an unread question display", turns)
	}
	if got := turns[0].TaskQuestionTask; got.GoalID != ref.GoalID || got.ID != ref.ID {
		t.Fatal("question display did not retain its Task identity", got, ref)
	}
	decisionReadInput(t, project)
	return d
}

func decisionReadUnchanged(t *testing.T, h http.Handler, s *store.Store, project, id, seq string) {
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	for _, path := range []string{"/api/decisions", "/api/decision/" + seq} {
		before := decisionSourceText(t, project)
		questions, err := s.HumanQuestions(t.Context(), ref)
		designOK(t, err)
		if len(questions) != 1 {
			t.Fatal("missing unanswered question before GET", path, questions)
		}
		decisionReadOK(t, h, path+"?project="+url.QueryEscape(id))
		after, err := s.HumanQuestions(t.Context(), ref)
		designOK(t, err)
		compareEqual(t, after, questions)
		if decisionSourceText(t, project) != before {
			t.Fatal("GET changed source, answer links, task or unread turn", path)
		}
	}
}

type decisionReadHistoryIDs struct {
	response, question, advisor, human, chat, turn, input int64
}

func decisionReadHistory(t *testing.T, h http.Handler, sa, sb *store.Store, a, b string, ids decisionReadIDs, left, right store.Decision) {
	alpha := decisionReadHistorySeed(t, sa, a, left, "alpha followup")
	beta := decisionReadHistorySeed(t, sb, b, right, "beta followup")
	if alpha != beta {
		t.Fatal("history fixture identities must collide across sources", alpha, beta)
	}
	beforeA, beforeB := decisionSourceText(t, a), decisionSourceText(t, b)
	for _, row := range []struct {
		project, marker, excluded string
		d                         store.Decision
		ids                       decisionReadHistoryIDs
	}{
		{ids.current, "alpha followup", "beta followup", left, alpha},
		{ids.other, "beta followup", "alpha followup", right, beta},
	} {
		query := "?project=" + url.QueryEscape(row.project)
		detail := decisionReadOK(t, h, "/api/decision/"+strconv.FormatInt(row.d.Seq, 10)+query)
		decisionReadHistoryShape(t, detail, row.d, row.ids, row.marker)
		response := decisionReadOK(t, h, "/api/decision/"+strconv.FormatInt(row.ids.response, 10)+query)
		if response["source_decision"] != strconv.FormatInt(row.d.Seq, 10) || response["source_input"] != strconv.FormatInt(row.ids.input, 10) {
			t.Fatal("response sources must be decimal strings", response)
		}
		decisionReadEmptyHistory(t, response)
		page := decisionReadOK(t, h, "/api/decisions"+query+"&goal=G-1&task=T-1&q="+url.QueryEscape(strings.ToUpper(row.marker)))
		rows, ok := page["rows"].([]any)
		if !ok || len(rows) != 2 || page["total"] != float64(2) || !decisionReadOptions(t, page, "G-1") {
			t.Fatal("search must include original D via its direct response", page)
		}
		if rows[0].(map[string]any)["seq"] != strconv.FormatInt(row.ids.response, 10) || rows[1].(map[string]any)["seq"] != detail["seq"] {
			t.Fatal("response search lost descending seq or original identity", page)
		}
		if strings.Contains(string(mustJSON(t, detail)), row.excluded) {
			t.Fatal("history crossed project sources", detail)
		}
		missing := decisionReadOK(t, h, "/api/decisions"+query+"&q="+url.QueryEscape(row.excluded))
		if missing["total"] != float64(0) {
			t.Fatal("response search crossed project sources", missing)
		}
	}
	if decisionSourceText(t, a) != beforeA || decisionSourceText(t, b) != beforeB {
		t.Fatal("history detail and search changed source rows or lifecycle")
	}
}

func decisionReadHistorySeed(t *testing.T, s *store.Store, project string, d store.Decision, marker string) decisionReadHistoryIDs {
	ctx := t.Context()
	ref := graph.TaskRef{GoalID: d.Goal, ID: d.Task}
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	designOK(t, s.Tell(ctx, ref, "resolve unrelated question", "human"))
	question, err := s.RecordDecisionQuestion(ctx, d.RunID, "linked-question", marker+" question", "explicit context", d.Seq, at)
	designOK(t, err)
	child, err := s.StartAdvisor(ctx, d.RunID, question.Seq, "question", question.Payload, at)
	designOK(t, err)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"%s question","instruction":"choose direction","reason":"human boundary"}`, question.Seq, marker)
	designOK(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, at))
	questions, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	if len(questions) != 1 {
		t.Fatal("expected the linked human question only", questions)
	}
	human := questions[0].Seq
	chat, turn, err := s.CompleteTaskQuestion(ctx, ref, human, "", marker+" display", at)
	designOK(t, err)
	answer, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: marker + " answer"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, answer.ID, answer.EditVersion, run, at)
	designOK(t, err)
	meta := store.DesignTurnMeta{TaskAnswers: []store.TaskAnswer{{Question: human, Text: marker + " answer"}}}
	designOK(t, s.AnswerDesignTurnThen(ctx, answer.ID, run, "accepted", meta, at, nil))
	inputs, err := s.TaskInputHistory(ctx, ref)
	designOK(t, err)
	if len(inputs) == 0 || inputs[len(inputs)-1].Kind != "human_answer" {
		t.Fatal("expected accepted human answer input", inputs)
	}
	input := inputs[len(inputs)-1].ID
	compareSQL(t, compareDB(t, project), `UPDATE tasks SET execution_selected=1 WHERE goal_id='G-1' AND id='T-1'`)
	designOK(t, s.AppendTaskRequest(ctx, d.RunID, `{"Items":[]}`, []int64{input}, at))
	response := d
	response.Seq, response.CallID = 0, "linked-response"
	response.SourceDecision, response.SourceInput = d.Seq, input
	response.Situation, response.Choice, response.Reason = "new situation", "new choice", marker
	response, err = s.RecordDecision(ctx, response, at)
	designOK(t, err)
	return decisionReadHistoryIDs{response.Seq, question.Seq, child.ID, human, chat, turn, input}
}

func decisionReadHistoryShape(t *testing.T, detail map[string]any, d store.Decision, ids decisionReadHistoryIDs, marker string) {
	if detail["response_status"] != "recorded" || detail["question_status"] != "linked" {
		t.Fatal("recorded history was replaced by fixed absence", detail)
	}
	if detail["task_chat"] != strconv.FormatInt(ids.chat, 10) {
		t.Fatal("decision link did not target the shared Goal room", detail)
	}
	response := decisionReadHistoryItem(t, detail, "responses")
	for key, value := range map[string]any{"seq": strconv.FormatInt(ids.response, 10), "run_id": strconv.FormatInt(d.RunID, 10), "at": detail["at"], "situation": "new situation", "choice": "new choice", "reason": marker, "source_input": strconv.FormatInt(ids.input, 10)} {
		if response[key] != value {
			t.Fatal("response JSON", key, response, value)
		}
	}
	question := decisionReadHistoryItem(t, detail, "questions")
	for key, value := range map[string]any{"seq": strconv.FormatInt(ids.question, 10), "run_id": strconv.FormatInt(d.RunID, 10), "question": marker + " question", "context": "explicit context"} {
		if question[key] != value {
			t.Fatal("question JSON", key, question, value)
		}
	}
	advice := decisionReadHistoryItem(t, question, "advice")
	for key, value := range map[string]any{"run_id": strconv.FormatInt(ids.advisor, 10), "request_id": strconv.FormatInt(ids.question, 10), "status": "human", "run_status": "succeeded", "instruction": "choose direction"} {
		if advice[key] != value {
			t.Fatal("question advice JSON", key, advice, value)
		}
	}
	decisionReadHumanHistory(t, advice, ids, marker, detail["at"])
}

func decisionReadHumanHistory(t *testing.T, advice map[string]any, ids decisionReadHistoryIDs, marker string, at any) {
	human, ok := advice["human_question"].(map[string]any)
	if !ok || human["seq"] != strconv.FormatInt(ids.human, 10) || human["chat_id"] != strconv.FormatInt(ids.chat, 10) || human["turn_id"] != strconv.FormatInt(ids.turn, 10) || human["at"] != at {
		t.Fatal("canonical human question identity and display link", advice)
	}
	body, ok := human["body"].(string)
	if !ok || !strings.Contains(body, marker+" question") {
		t.Fatal("human question lost canonical body", human)
	}
	answer := decisionReadHistoryItem(t, human, "answers")
	if answer["input_id"] != strconv.FormatInt(ids.input, 10) || answer["body"] != marker+" answer" {
		t.Fatal("accepted answer JSON", answer)
	}
	for _, key := range []string{"source_turn", "at"} {
		if value, ok := answer[key].(string); !ok || value == "" {
			t.Fatal("answer must retain source identity and time", key, answer)
		}
	}
	decisionReadAnswerSource(t, answer, marker)
}

func decisionReadAnswerSource(t *testing.T, answer map[string]any, marker string) {
	t.Helper()
	src, ok := answer["source"].(map[string]any)
	entries, entriesOK := src["entries"].([]any)
	if !ok || !entriesOK || len(entries) != 3 {
		t.Fatal("accepted chat answer must include source entries", answer)
	}
	for i, want := range [][2]string{{"question", marker + " display"}, {"human", marker + " answer"}, {"designer", "accepted"}} {
		entry := entries[i].(map[string]any)
		if entry["role"] != want[0] || entry["text"] != want[1] {
			t.Fatalf("source entry %d = %+v; want %v", i, entry, want)
		}
	}
}

func decisionReadHistoryItem(t *testing.T, body map[string]any, key string) map[string]any {
	items, ok := body[key].([]any)
	if !ok || len(items) != 1 {
		t.Fatal("expected one history item", key, body)
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatal("expected history object", key, items)
	}
	return item
}

func decisionReadInput(t *testing.T, project string) {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at) VALUES('G-1','T-1','tell','keep-me','2026-03-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
}

func decisionReadSchemaProject(t *testing.T) string {
	dir := t.TempDir()
	path := filepath.Join(dir, ".theora", "data", "core.sqlite3")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE goals(id TEXT)`); err != nil {
		t.Fatal(err)
	}
	return dir
}

func decisionReadSources(t *testing.T, project string) decisionReadIDs {
	var ids decisionReadIDs
	for _, source := range consoleProjectSources(project).Sources {
		switch {
		case source.Current:
			ids.current = source.ID
		case strings.Contains(source.Error, "DB schema version mismatch"):
			ids.broken = source.ID
		case source.Error == "":
			ids.other = source.ID
		default:
			t.Fatal(source.Error)
		}
	}
	if ids.current == "" || ids.other == "" || ids.broken == "" || ids.current == ids.other {
		t.Fatalf("%+v", ids)
	}
	return ids
}

func decisionReadEngine(t *testing.T) (net.Listener, <-chan struct{}) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hit := make(chan struct{}, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			conn.Close()
			hit <- struct{}{}
		}
	}()
	return ln, hit
}

func decisionReadEngineQuiet(t *testing.T, hit <-chan struct{}) {
	select {
	case <-hit:
		t.Fatal("decision read contacted the engine")
	default:
	}
}

func decisionReadIdentity(t *testing.T, h http.Handler, ids decisionReadIDs, seq string) {
	startup := decisionReadOK(t, h, "/api/decisions")
	other := decisionReadOK(t, h, "/api/decisions?project="+url.QueryEscape(ids.other))
	if startup["project"] != ids.current || other["project"] != ids.other || startup["page"] != float64(1) || startup["total"] != float64(1) {
		t.Fatal(startup["project"], other["project"], startup["page"], startup["total"])
	}
	if decisionReadRow(t, other)["situation"] != "beta boundary" || strings.Contains(string(mustJSON(t, startup)), "beta boundary") || strings.Contains(string(mustJSON(t, other)), "alpha boundary") {
		t.Fatal("decision list crossed project sources", startup, other)
	}
	left := decisionReadRow(t, startup)
	detail := decisionReadOK(t, h, "/api/decision/"+seq+"?project="+url.QueryEscape(ids.current))
	decisionReadSame(t, left, detail, ids.current, "alpha boundary")
	rightDetail := decisionReadOK(t, h, "/api/decision/"+seq+"?project="+url.QueryEscape(ids.other))
	if rightDetail["situation"] != "beta boundary" || rightDetail["project"] != ids.other {
		t.Fatal(rightDetail)
	}
	decisionReadFilters(t, h, ids)
	task := decisionReadOK(t, h, "/api/task/G-1/T-1")
	if _, ok := task["decisions"]; ok {
		t.Fatal("task detail embedded decisions", task)
	}
	if _, ok := task["advice"]; ok {
		t.Fatal("task detail embedded advice", task)
	}
}

func decisionReadSame(t *testing.T, row, detail map[string]any, project, situation string) {
	for _, key := range []string{"seq", "goal", "task", "goal_title", "task_title", "situation", "choice", "verdict", "at"} {
		if row[key] != detail[key] {
			t.Fatalf("%s list %v detail %v", key, row[key], detail[key])
		}
	}
	if detail["project"] != project || row["situation"] != situation || row["goal"] != "G-1" || row["task"] != "T-1" {
		t.Fatal(detail, row)
	}
	decisionReadShape(t, row, detail)
}

func decisionReadShape(t *testing.T, row, detail map[string]any) {
	if _, ok := row["seq"].(string); !ok {
		t.Fatal("seq is not a decimal string", row["seq"])
	}
	for _, key := range []string{"reason", "advice", "paths", "run_id", "response_status", "responses", "questions", "source_decision", "source_input"} {
		if _, ok := row[key]; ok {
			t.Fatal("list included detail", key, row)
		}
	}
	if detail["response_status"] != "unrecorded" || detail["question_status"] != "unlinked" || detail["attempt"] != float64(1) {
		t.Fatal(detail)
	}
	decisionReadEmptyHistory(t, detail)
	for _, key := range []string{"source_decision", "source_input"} {
		if _, ok := detail[key]; ok {
			t.Fatal("unreferenced decision must omit incoming sources", key, detail)
		}
	}
	reason, _ := detail["reason"].(string)
	if _, ok := detail["run_id"].(string); !ok || !strings.Contains(reason, "https://evil.example/design/9") || strings.Contains(string(mustJSON(t, detail)), "/design/9?source=") || detail["href"] != nil {
		t.Fatal("model URL became an internal link", detail)
	}
}

func decisionReadEmptyHistory(t *testing.T, detail map[string]any) {
	for _, key := range []string{"responses", "questions"} {
		if values, ok := detail[key].([]any); !ok || len(values) != 0 {
			t.Fatal("unlinked history must be an empty array", key, detail)
		}
	}
}

func decisionReadFilters(t *testing.T, h http.Handler, ids decisionReadIDs) {
	matched := decisionReadOK(t, h, "/api/decisions?"+url.Values{"goal": {"G-1"}, "task": {"T-1"}, "verdict": {"waiting"}, "q": {"alpha boundary"}}.Encode())
	if matched["total"] != float64(1) || matched["page"] != float64(1) || !decisionReadOptions(t, matched, "G-1") {
		t.Fatal(matched)
	}
	for _, path := range []string{
		"/api/decisions?q=beta",
		"/api/decisions?" + url.Values{"q": {"%"}}.Encode(),
		"/api/decisions?goal=G-999",
		"/api/decisions?page=2",
		"/api/decisions?project=" + url.QueryEscape(ids.other) + "&verdict=ok",
	} {
		page := decisionReadOK(t, h, path)
		rows, _ := page["rows"].([]any)
		if page["project"] == "" || len(rows) != 0 || strings.Contains(string(mustJSON(t, page)), "alpha boundary") {
			t.Fatal(path, page)
		}
	}
	beyond := decisionReadOK(t, h, "/api/decisions?page=2")
	if beyond["total"] != float64(1) || beyond["page"] != float64(2) {
		t.Fatal(beyond)
	}
}

func decisionReadOptions(t *testing.T, page map[string]any, goal string) bool {
	options, ok := page["goal_options"].([]any)
	return ok && len(options) == 1 && options[0] == goal
}

func decisionReadRejects(t *testing.T, h http.Handler, ids decisionReadIDs, seq string) {
	for _, path := range []string{
		"/api/decisions?project=unknown",
		"/api/decisions?project=" + ids.other + "&project=" + ids.other,
		"/api/decisions?sort=seq",
		"/api/decisions?task=T-1",
		"/api/decisions?goal=Goal",
		"/api/decisions?goal=absent",
		"/api/decisions?goal=G-1&task=t",
		"/api/decisions?verdict=human",
		"/api/decisions?page=0",
		"/api/decisions?page=01",
		"/api/decisions?page=%ZZ",
		"/api/decisions?page=1;q=a",
		"/api/decisions?project=" + url.QueryEscape(filepath.Join(t.TempDir(), "core.sqlite3")),
		"/api/decisions?project=startup",
		"/api/decision/" + seq + "?q=extra",
		"/api/decision/" + seq + "?project=" + ids.other + "&project=" + ids.other,
		"/api/decision/" + seq + "?project=%ZZ",
	} {
		out := decisionRequest(h, http.MethodGet, path, "localhost:1234", nil)
		if out.Code != 400 || strings.Contains(out.Body.String(), `"rows"`) {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
	decisionReadBoundary(t, h, seq)
	missing := decisionRequest(h, http.MethodGet, "/api/decision/999999", "localhost:1234", nil)
	if missing.Code != 404 || strings.Contains(missing.Body.String(), "alpha") {
		t.Fatal(missing.Code, missing.Body)
	}
	padded := decisionRequest(h, http.MethodGet, "/api/decision/0"+seq, "localhost:1234", nil)
	if padded.Code != 404 || strings.Contains(padded.Body.String(), "alpha boundary") {
		t.Fatal("noncanonical seq returned a decision", padded.Code, padded.Body)
	}
}

func decisionReadBoundary(t *testing.T, h http.Handler, seq string) {
	host := decisionRequest(h, http.MethodGet, "/api/decisions", "evil.example", nil)
	funnel := decisionRequest(h, http.MethodGet, "/api/decisions", "localhost:1234", map[string]string{"Tailscale-Funnel-Request": "1"})
	site := decisionRequest(h, http.MethodGet, "/api/decision/"+seq, "localhost:1234", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if host.Code != 403 || funnel.Code != 403 || site.Code != 403 {
		t.Fatal(host.Code, funnel.Code, site.Code, host.Body, funnel.Body, site.Body)
	}
	if strings.Contains(host.Body.String()+funnel.Body.String()+site.Body.String(), "alpha boundary") {
		t.Fatal("rejected request returned decision text")
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		for _, path := range []string{"/api/decisions", "/api/decision/" + seq} {
			out := decisionRequest(h, method, path, "localhost:1234", nil)
			if out.Code != http.StatusMethodNotAllowed || out.Header().Get("Allow") != http.MethodGet {
				t.Fatalf("%s %s: %d %s", method, path, out.Code, out.Header().Get("Allow"))
			}
		}
	}
}

func decisionReadOtherEvent(t *testing.T, h http.Handler, s *store.Store, project, id string) {
	run := seedRun(t, s, "implement", 2)
	if err := s.AppendEvent(context.Background(), run, "note", `{"ordinary":"not-a-decision"}`, time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	seq := int64(999999)
	before := decisionSourceText(t, project)
	out := decisionRequest(h, http.MethodGet, "/api/decision/"+strconv.FormatInt(seq, 10)+"?project="+url.QueryEscape(id), "localhost:1234", nil)
	if out.Code != 404 || strings.Contains(out.Body.String(), "not-a-decision") || strings.Contains(out.Body.String(), `"situation"`) {
		t.Fatal(out.Code, out.Body)
	}
	if decisionSourceText(t, project) != before {
		t.Fatal("missing decision read changed source rows")
	}
}

func decisionReadBroken(t *testing.T, h http.Handler, s *store.Store, project, id string) {
	seedRun(t, s, "implement", 3)
	if _, err := compareDB(t, project).Exec(`UPDATE decisions SET paths='invalid json'`); err != nil {
		t.Fatal(err)
	}
	before := decisionSourceText(t, project)
	out := decisionRequest(h, http.MethodGet, "/api/decisions?project="+url.QueryEscape(id), "localhost:1234", nil)
	if out.Code == 200 || strings.Contains(out.Body.String(), `"rows"`) {
		t.Fatal("broken decision became an empty or successful list", out.Code, out.Body)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:1234/api/decisions?project="+url.QueryEscape(id), nil).WithContext(cancelled)
	stopped := httptest.NewRecorder()
	h.ServeHTTP(stopped, req)
	if stopped.Code == 200 || strings.Contains(stopped.Body.String(), `"rows"`) {
		t.Fatal("cancelled read returned a list", stopped.Code, stopped.Body)
	}
	if decisionSourceText(t, project) != before {
		t.Fatal("failed decision read changed source rows")
	}
}

func decisionReadSchema(t *testing.T, h http.Handler, id, before, project string) {
	out := decisionRequest(h, http.MethodGet, "/api/decisions?project="+url.QueryEscape(id), "localhost:1234", nil)
	if out.Code == 200 || strings.Contains(out.Body.String(), `"rows"`) || !strings.Contains(out.Body.String(), "DB schema version mismatch") {
		t.Fatal(out.Code, out.Body)
	}
	if decisionSchemaNames(t, project) != before {
		t.Fatal("unsupported schema was migrated", decisionSchemaNames(t, project))
	}
}

func decisionReadOK(t *testing.T, h http.Handler, path string) map[string]any {
	out := decisionRequest(h, http.MethodGet, path, "localhost:1234", nil)
	if out.Code != 200 || out.Header().Get("Cache-Control") != "no-store" || !strings.Contains(out.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%s: %d %q %s", path, out.Code, out.Header().Get("Content-Type"), out.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
		t.Fatal(path, err, out.Body)
	}
	return body
}

func decisionReadRow(t *testing.T, page map[string]any) map[string]any {
	rows, ok := page["rows"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatal(page)
	}
	row, ok := rows[0].(map[string]any)
	if !ok {
		t.Fatal(rows[0])
	}
	return row
}

func decisionRequest(h http.Handler, method, path, host string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+host+path, nil)
	req.Host = host
	for key, value := range header {
		req.Header.Set(key, value)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func decisionSourceText(t *testing.T, project string) string {
	return decisionSQL(t, project, []string{
		`SELECT * FROM events ORDER BY seq`,
		`SELECT * FROM decisions ORDER BY id`,
		`SELECT * FROM advisor_questions ORDER BY id`,
		`SELECT * FROM advisor_requests ORDER BY run_id`,
		`SELECT * FROM human_questions ORDER BY id`,
		`SELECT * FROM tasks ORDER BY goal_id,id`,
		`SELECT * FROM task_inputs ORDER BY id`,
		`SELECT * FROM design_chats ORDER BY id`,
		`SELECT * FROM design_turns ORDER BY id`,
		`SELECT * FROM runs ORDER BY id`,
	})
}

func decisionSchemaNames(t *testing.T, project string) string {
	return decisionSQL(t, project, []string{`SELECT type,name,COALESCE(sql,'') FROM sqlite_master ORDER BY type,name`})
}

func decisionSQL(t *testing.T, project string, queries []string) string {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var b strings.Builder
	for _, query := range queries {
		rows, err := db.Query(query)
		if err != nil {
			t.Fatal(query, err)
		}
		b.WriteString(decisionSQLRows(t, rows))
		rows.Close()
	}
	return b.String()
}

func decisionSQLRows(t *testing.T, rows *sql.Rows) string {
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for rows.Next() {
		values, pointers := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(encoded)
		b.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
