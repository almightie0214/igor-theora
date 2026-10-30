package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDecisionView(t *testing.T) {
	t.Run("history attribution filters and pages", checkDecisionViewPages)
	t.Run("source advice lifetime and separate commits", checkDecisionViewAdvice)
	t.Run("unlinked responses questions and deleted room", checkDecisionViewLinks)
	t.Run("one snapshot across source reads", checkDecisionViewSnapshot)
	t.Run("invalid and broken sources", checkDecisionViewErrors)
	t.Run("decimal wire identities", checkDecisionViewWire)
}

func decisionViewRun(t *testing.T, s *Store, ref graph.TaskRef, attempt int, parent int64) int64 {
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: attempt, Round: 2, ParentRun: parent, Stage: "implement", StartedAt: designAt()})
	designError(t, err, nil)
	return id
}

func decisionViewRecord(t *testing.T, s *Store, run int64, call string) Decision {
	ctx := context.Background()
	r, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", run))
	designError(t, err, nil)
	var ref graph.TaskRef
	designError(t, s.db.QueryRow(runTaskSQL("?1"), run).Scan(&ref.GoalID, &ref.ID), nil)
	d, err := s.RecordDecision(ctx, Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: r.Attempt, Round: r.Round, Lane: r.ParentRun != 0, CallID: call, Situation: "situation " + call, Choice: "choice", Reason: "literal %_ ' OR 1=1 --", Paths: []string{"core/store/"}}, designAt())
	designError(t, err, nil)
	return d
}

func decisionViewStart(t *testing.T, s *Store, d Decision) Run {
	var payload string
	designError(t, s.db.QueryRow("SELECT payload FROM events WHERE seq=?", d.Seq).Scan(&payload), nil)
	r, err := s.StartAdvisor(context.Background(), d.RunID, d.Seq, "decision", payload, designAt())
	designError(t, err, nil)
	return r
}

func decisionViewDetail(t *testing.T, s *Store, d Decision) DecisionView {
	v, err := s.DecisionDetail(context.Background(), d.Seq)
	designError(t, err, nil)
	return v
}

func checkDecisionViewPages(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	ctx := context.Background()
	old := decisionViewRun(t, s, ref, 1, 0)
	first := decisionViewRecord(t, s, old, "old")
	parent := decisionViewRun(t, s, ref, 2, 0)
	lane := decisionViewRun(t, s, graph.TaskRef{GoalID: LanesGoal, ID: LanesTask}, 2, parent)
	last := first
	for i := 0; i < 50; i++ {
		last = decisionViewRecord(t, s, lane, fmt.Sprint(i))
	}
	other := decisionViewRun(t, s, graph.TaskRef{GoalID: ref.GoalID, ID: "b"}, 1, 0)
	decisionViewRecord(t, s, other, "other-task")
	addExecutionGoal(t, s, "another", "task")
	decisionViewRecord(t, s, decisionViewRun(t, s, graph.TaskRef{GoalID: "another", ID: "task"}, 1, 0), "other-goal")
	designError(t, s.AppendEvent(ctx, parent, "note", `{"message":"not a decision"}`, designAt()), nil)
	_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='g' AND id='a'`)
	designError(t, err, nil)
	q := DecisionQuery{Goal: ref.GoalID, Task: ref.ID, Page: 1}
	page, err := s.DecisionList(ctx, q)
	designError(t, err, nil)
	if page.Total != 51 || len(page.Rows) != 50 || page.Rows[0].Seq != strconv.FormatInt(last.Seq, 10) || !reflect.DeepEqual(page.GoalOptions, []string{"another", "g"}) {
		t.Fatalf("first page: %+v", page)
	}
	q.Page = 2
	page, err = s.DecisionList(ctx, q)
	designError(t, err, nil)
	if page.Total != 51 || len(page.Rows) != 1 || page.Rows[0].Seq != strconv.FormatInt(first.Seq, 10) {
		t.Fatal(page)
	}
	q.Page = int(^uint(0) >> 1)
	page, err = s.DecisionList(ctx, q)
	designError(t, err, nil)
	if page.Total != 51 || page.Page != q.Page || len(page.Rows) != 0 {
		t.Fatal(page)
	}
	v := decisionViewDetail(t, s, last)
	gotIdentity := []any{v.Lane, v.Goal, v.Task, v.Attempt, v.Round, v.ParentRun, v.RunID, v.GoalTitle, v.TaskTitle, v.Paths}
	wantIdentity := []any{true, "g", "a", 2, 2, strconv.FormatInt(parent, 10), strconv.FormatInt(lane, 10), "goal", "first", last.Paths}
	if !reflect.DeepEqual(gotIdentity, wantIdentity) {
		t.Fatal(v)
	}
	oldView := decisionViewDetail(t, s, first)
	if !reflect.DeepEqual([]any{oldView.Attempt, oldView.Lane, oldView.ParentRun}, []any{1, false, ""}) {
		t.Fatal(oldView)
	}
	checkDecisionViewSearch(t, s, q, v.Seq)
}

func checkDecisionViewSearch(t *testing.T, s *Store, q DecisionQuery, seq string) {
	for _, row := range []struct {
		text, verdict string
		total         int
	}{
		{"D" + seq, "unrecorded", 1}, {"LITERAL %_ ' OR 1=1 --", "unrecorded", 51}, {"%missing", "", 0}, {"FIRST", "waiting", 0}, {"FIRST", "unrecorded", 51},
	} {
		q.Page, q.Q, q.Verdict = 1, row.text, row.verdict
		page, err := s.DecisionList(context.Background(), q)
		designError(t, err, nil)
		if page.Total != row.total {
			t.Fatalf("query %+v: %+v", row, page)
		}
	}
}

func checkDecisionViewAdvice(t *testing.T) {
	s, path := newExecutionStore(t)
	ref := seedUpdateGoal(t, s)
	ctx, at := context.Background(), designAt()
	parent := decisionViewRun(t, s, ref, 1, 0)
	inactive := decisionViewRecord(t, s, parent, "inactive")
	designError(t, s.ActivateTaskInputs(ctx), nil)
	waiting := decisionViewRecord(t, s, parent, "waiting")
	if decisionViewDetail(t, s, inactive).Verdict != "unrecorded" || decisionViewDetail(t, s, waiting).Verdict != "waiting" {
		t.Fatal("missing advice became successful")
	}
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	child := decisionViewStart(t, s, waiting)
	if decisionViewDetail(t, reader, waiting).Verdict != "running" {
		t.Fatal("separate request commit not visible")
	}
	designError(t, s.FinishAdvisor(ctx, child.ID, "interrupted", graph.Interrupted, "{}", Usage{}, at), nil)
	child = decisionViewStart(t, s, waiting)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"redirect","instruction":"Instruction TOKEN","reason":"change"}`, waiting.Seq)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, at), nil)
	v := decisionViewDetail(t, reader, waiting)
	if v.Verdict != "redirect" || len(v.Advice) != 2 || v.Advice[0].RunStatus != "interrupted" || v.Advice[0].Status != "error" || v.Advice[1].RunID != strconv.FormatInt(child.ID, 10) || v.Advice[1].Result != result || v.ResponseStatus != "unrecorded" {
		t.Fatal(v)
	}
	page, err := reader.DecisionList(ctx, DecisionQuery{Goal: ref.GoalID, Verdict: "redirect", Q: "instruction token", Page: 1})
	designError(t, err, nil)
	if page.Total != 1 || page.Rows[0] != v.DecisionRow {
		t.Fatal(page)
	}
	checkDecisionViewOutcomes(t, s, reader, parent)
	designError(t, reader.Close(), nil)
	reopened, err := Open(path)
	designError(t, err, nil)
	defer reopened.Close()
	if got := decisionViewDetail(t, reopened, waiting); !reflect.DeepEqual(v, got) {
		t.Fatalf("reopen changed projection: %+v", got)
	}
}

func checkDecisionViewOutcomes(t *testing.T, s, reader *Store, parent int64) {
	ctx, at := context.Background(), designAt()
	for _, outcome := range []string{"ok", "error"} {
		d := decisionViewRecord(t, s, parent, outcome)
		r := decisionViewStart(t, s, d)
		status, failure := "succeeded", graph.Failure("")
		body := fmt.Sprintf(`{"request_id":%d,"verdict":"ok"}`, d.Seq)
		if outcome == "error" {
			status, failure = "failed", graph.Interrupted
			body = fmt.Sprintf(`{"request_id":%d,"error":"provider failed"}`, d.Seq)
		}
		// The canonical result can precede its input/event linking commit.
		designError(t, s.FinishRun(ctx, r.ID, status, failure, body, Usage{}, at), nil)
		got := decisionViewDetail(t, reader, d)
		if got.Verdict != outcome || got.Advice[0].Result != body {
			t.Fatal(got)
		}
		designError(t, s.LinkAdvisorInputs(ctx), nil)
		if after := decisionViewDetail(t, reader, d); !reflect.DeepEqual(got, after) {
			t.Fatal("separate linking commit changed canonical projection", got, after)
		}
	}
}

func checkDecisionViewLinks(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	var parent int64
	designError(t, s.db.QueryRow(`SELECT parent_run FROM runs WHERE id=(SELECT run_id FROM events WHERE seq=?)`, f.question).Scan(&parent), nil)
	d := decisionViewRecord(t, s, parent, "original")
	r := decisionViewStart(t, s, d)
	designError(t, s.FinishAdvisor(ctx, r.ID, "succeeded", "", fmt.Sprintf(`{"request_id":%d,"verdict":"redirect","instruction":"choose another"}`, d.Seq), Usage{}, at), nil)
	_, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, "explicit answer", at)
	designError(t, err, nil)
	decisionViewRecord(t, s, parent, "subsequent response mentions D"+fmt.Sprint(d.Seq))
	before := decisionViewSourceState(t, s, f.chat)
	v := decisionViewDetail(t, s, d)
	page, err := s.DecisionList(ctx, DecisionQuery{Goal: "g", Task: "a", Page: 1})
	designError(t, err, nil)
	if page.Total != 2 || v.TaskChat != strconv.FormatInt(f.chat, 10) || v.ResponseStatus != "unrecorded" || v.QuestionStatus != "unlinked" || v.Verdict != "redirect" || len(v.Responses) != 0 || len(v.Questions) != 0 {
		t.Fatal(v, page)
	}
	if got := decisionViewSourceState(t, s, f.chat); !reflect.DeepEqual(before, got) {
		t.Fatal("read changed canonical rows or state")
	}
	designError(t, s.AnswerDesignTurn(ctx, f.turn, f.run, "done", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, f.run, "succeeded", "", "{}", Usage{}, at), nil)
	_, err = s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id='g' AND id='a'`)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, f.chat), nil)
	if got := decisionViewDetail(t, s, d); got.TaskChat != "" || got.QuestionStatus != "unlinked" || got.Verdict != v.Verdict {
		t.Fatal("deleted room changed decision history", got)
	}
}

func decisionViewSourceState(t *testing.T, s *Store, chat int64) []any {
	c, turns := readDesignChat(t, s, chat)
	var inputs string
	designError(t, s.db.QueryRow(`SELECT json_group_array(json_array(id,goal_id,task_id,kind,body,created_at,source_event,source_decision,source_question,source_run,delivered_run,maestro_run)) FROM (SELECT * FROM task_inputs ORDER BY id)`).Scan(&inputs), nil)
	return []any{goalUpdateSnapshot(t, s), inputs, c, turns}
}

func checkDecisionViewSnapshot(t *testing.T) {
	s, path := newExecutionStore(t)
	ref := seedUpdateGoal(t, s)
	ctx, at := context.Background(), designAt()
	parent := decisionViewRun(t, s, ref, 1, 0)
	d := decisionViewRecord(t, s, parent, "first")
	child := decisionViewStart(t, s, d)
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	var writeErr error
	called := false
	wrapGoalCardRead(t, reader, path, "SELECT r.id,r.status", func() {
		called = true
		writeErr = s.FinishAdvisor(ctx, child.ID, "succeeded", "", fmt.Sprintf(`{"request_id":%d,"verdict":"ok"}`, d.Seq), Usage{}, at)
		if writeErr == nil {
			_, writeErr = s.db.Exec(`UPDATE goals SET title='new title' WHERE id='g'`)
		}
		if writeErr == nil {
			_, writeErr = s.RecordDecision(ctx, Decision{RunID: parent, Goal: "g", Task: "a", CallID: "later", Situation: "later", Choice: "later", Reason: "later", Attempt: 1, Round: 2}, at)
		}
	})
	page, err := reader.DecisionList(ctx, DecisionQuery{Verdict: "running", Page: 1})
	designError(t, err, nil)
	designError(t, writeErr, nil)
	if !called || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].GoalTitle != "goal" || !reflect.DeepEqual(page.GoalOptions, []string{"g"}) {
		t.Fatalf("mixed snapshot: %+v", page)
	}
	next, err := reader.DecisionList(ctx, DecisionQuery{Page: 1})
	designError(t, err, nil)
	if next.Total != 2 || next.Rows[1].Verdict != "ok" || next.Rows[0].GoalTitle != "new title" {
		t.Fatal("next snapshot did not see commits", next)
	}
}

func checkDecisionViewWire(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	first := decisionViewRun(t, s, ref, 1, 0)
	decisionViewRecord(t, s, first, "seed")
	_, err := s.db.Exec(`UPDATE sqlite_sequence SET seq=9007199254740992 WHERE name IN ('runs','events')`)
	designError(t, err, nil)
	run := decisionViewRun(t, s, ref, 2, 0)
	d := decisionViewRecord(t, s, run, "large")
	child := decisionViewStart(t, s, d)
	data, err := json.Marshal(decisionViewDetail(t, s, d))
	designError(t, err, nil)
	var wire map[string]any
	designError(t, json.Unmarshal(data, &wire), nil)
	if _, ok := wire["source_decision"]; ok {
		t.Fatal("unreferenced decision has an incoming source", wire)
	}
	if _, ok := wire["source_input"]; ok || !reflect.DeepEqual(wire["responses"], []any{}) || !reflect.DeepEqual(wire["questions"], []any{}) {
		t.Fatal("absent references or empty history changed wire shape", wire)
	}
	advice := wire["advice"].([]any)[0].(map[string]any)
	got := []any{wire["seq"], wire["run_id"], advice["run_id"], advice["request_id"]}
	want := []any{strconv.FormatInt(d.Seq, 10), strconv.FormatInt(run, 10), strconv.FormatInt(child.ID, 10), strconv.FormatInt(d.Seq, 10)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wire identity lost decimal precision: %s", data)
	}
}

func checkDecisionViewErrors(t *testing.T) {
	for _, source := range []string{"shape", "metadata", "event owner", "request", "result"} {
		t.Run(source, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			ctx := context.Background()
			parent := decisionViewRun(t, s, ref, 1, 0)
			d := decisionViewRecord(t, s, parent, "valid")
			switch source {
			case "shape", "metadata", "event owner":
				body := `{"decision":[]}`
				if source == "metadata" {
					body = `{"decision":{"run_id":1}}`
				} else if source == "event owner" {
					data, err := json.Marshal(map[string]any{"decision": d})
					designError(t, err, nil)
					body = string(data)
					parent = decisionViewRun(t, s, ref, 2, 0)
				}
				designError(t, s.AppendEvent(ctx, parent, "note", body, designAt()), nil)
				designError(t, s.db.QueryRow("SELECT MAX(seq) FROM events").Scan(&d.Seq), nil)
			case "request":
				r := decisionViewStart(t, s, d)
				designError(t, s.AppendEvent(ctx, r.ID, "note", fmt.Sprintf(`{"advisor_request":{"id":%d,"kind":"decision","body":"wrong"}}`, d.Seq), designAt()), nil)
			case "result":
				r := decisionViewStart(t, s, d)
				designError(t, s.FinishRun(ctx, r.ID, "succeeded", "", `{"request_id":999,"verdict":"ok"}`, Usage{}, designAt()), nil)
			}
			if _, err := s.DecisionDetail(ctx, d.Seq); err == nil {
				t.Fatal("broken detail accepted")
			}
			if _, err := s.DecisionList(ctx, DecisionQuery{Page: 1}); err == nil {
				t.Fatal("broken source became empty or successful list")
			}
		})
	}
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	ctx := context.Background()
	run := decisionViewRun(t, s, ref, 1, 0)
	designError(t, s.AppendEvent(ctx, run, "note", `{"ordinary":true}`, designAt()), nil)
	var seq int64
	designError(t, s.db.QueryRow("SELECT MAX(seq) FROM events").Scan(&seq), nil)
	_, err := s.DecisionDetail(ctx, seq)
	designError(t, err, ErrDecisionNotFound)
	for _, q := range []DecisionQuery{{Page: 0}, {Page: 1, Task: "a"}, {Page: 1, Verdict: "human"}, {Page: 1, Verdict: "ok|redirect"}} {
		if _, err := s.DecisionList(ctx, q); err == nil {
			t.Fatal("invalid query accepted", q)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.DecisionList(cancelled, DecisionQuery{Page: 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	_, err = s.DecisionDetail(cancelled, seq)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
