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
	t.Run("human answer source variants", checkDecisionViewAnswerSources)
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
	r, err := s.StartAdvisor(context.Background(), d.RunID, d.Seq, "decision", "", designAt())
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
	other := decisionViewRun(t, s, graph.TaskRef{GoalID: ref.GoalID, ID: "T-2"}, 1, 0)
	decisionViewRecord(t, s, other, "other-task")
	anotherGoal, anotherTasks := addExecutionGoal(t, s, 1)
	decisionViewRecord(t, s, decisionViewRun(t, s, graph.TaskRef{GoalID: anotherGoal, ID: anotherTasks[0]}, 1, 0), "other-goal")
	designError(t, s.AppendEvent(ctx, parent, "note", `{"message":"not a decision"}`, designAt()), nil)
	_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-1'`)
	designError(t, err, nil)
	q := DecisionQuery{Goal: ref.GoalID, Task: ref.ID, Page: 1}
	page, err := s.DecisionList(ctx, q)
	designError(t, err, nil)
	if page.Total != 51 || len(page.Rows) != 50 || page.Rows[0].Seq != strconv.FormatInt(last.Seq, 10) || !reflect.DeepEqual(page.GoalOptions, []string{"G-1", "G-2"}) {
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
	wantIdentity := []any{true, "G-1", "T-1", 2, 2, strconv.FormatInt(parent, 10), strconv.FormatInt(lane, 10), "goal", "first", last.Paths}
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
		{"D" + seq, "waiting", 1}, {"LITERAL %_ ' OR 1=1 --", "waiting", 51}, {"%missing", "", 0}, {"FIRST", "waiting", 51},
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
	waiting := decisionViewRecord(t, s, parent, "waiting")
	if decisionViewDetail(t, s, waiting).Verdict != "waiting" {
		t.Fatal("missing advice became successful")
	}
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	child := decisionViewStart(t, s, waiting)
	if decisionViewDetail(t, reader, waiting).Verdict != "running" {
		t.Fatal("separate request commit not visible")
	}
	designError(t, s.FinishAdvisor(ctx, child.ID, "interrupted", graph.Interrupted, "{}", at), nil)
	child = decisionViewStart(t, s, waiting)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"redirect","instruction":"Instruction TOKEN","reason":"change"}`, waiting.Seq)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, at), nil)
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
		// The result and its linked input commit together.
		designError(t, s.FinishAdvisor(ctx, r.ID, status, failure, body, at), nil)
		got := decisionViewDetail(t, reader, d)
		if got.Verdict != outcome || got.Advice[0].Result != body {
			t.Fatal(got)
		}
	}
}

func checkDecisionViewLinks(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	var parent int64
	designError(t, s.db.QueryRow(`SELECT parent_run FROM runs WHERE id=(SELECT advisor_run FROM human_questions WHERE id=?)`, f.question).Scan(&parent), nil)
	d := decisionViewRecord(t, s, parent, "original")
	r := decisionViewStart(t, s, d)
	designError(t, s.FinishAdvisor(ctx, r.ID, "succeeded", "", fmt.Sprintf(`{"request_id":%d,"verdict":"redirect","instruction":"choose another"}`, d.Seq), at), nil)
	completeTaskAnswer(t, s, f.turn, f.run, f.question, "explicit answer")
	decisionViewRecord(t, s, parent, "subsequent response mentions D"+fmt.Sprint(d.Seq))
	before := decisionViewSourceState(t, s, f.chat)
	v := decisionViewDetail(t, s, d)
	page, err := s.DecisionList(ctx, DecisionQuery{Goal: "G-1", Task: "T-1", Page: 1})
	designError(t, err, nil)
	if page.Total != 2 || v.TaskChat != strconv.FormatInt(f.chat, 10) || v.ResponseStatus != "unrecorded" || v.QuestionStatus != "unlinked" || v.Verdict != "redirect" || len(v.Responses) != 0 || len(v.Questions) != 0 {
		t.Fatal(v, page)
	}
	if got := decisionViewSourceState(t, s, f.chat); !reflect.DeepEqual(before, got) {
		t.Fatal("read changed canonical rows or state")
	}
	designError(t, s.FinishRun(ctx, f.run, "succeeded", "", "{}", at), nil)
	_, err = s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id='G-1'`)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, f.chat), nil)
	if got := decisionViewDetail(t, s, d); got.TaskChat != "" || got.QuestionStatus != "unlinked" || got.Verdict != v.Verdict {
		t.Fatal("deleted room changed decision history", got)
	}
}

func decisionViewSourceState(t *testing.T, s *Store, chat int64) []any {
	c, turns := readDesignChat(t, s, chat)
	var inputs string
	designError(t, s.db.QueryRow(`SELECT json_group_array(json_array(id,goal_id,task_id,kind,body,created_at,source_turn,source_decision,source_question,source_run,delivered_run)) FROM (SELECT * FROM task_inputs ORDER BY id)`).Scan(&inputs), nil)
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
		writeErr = s.FinishAdvisor(ctx, child.ID, "succeeded", "", fmt.Sprintf(`{"request_id":%d,"verdict":"ok"}`, d.Seq), at)
		if writeErr == nil {
			_, writeErr = s.db.Exec(`UPDATE goals SET title='new title' WHERE id='G-1'`)
		}
		if writeErr == nil {
			_, writeErr = s.RecordDecision(ctx, Decision{RunID: parent, Goal: "G-1", Task: "T-1", CallID: "later", Situation: "later", Choice: "later", Reason: "later", Attempt: 1, Round: 2}, at)
		}
	})
	page, err := reader.DecisionList(ctx, DecisionQuery{Verdict: "running", Page: 1})
	designError(t, err, nil)
	designError(t, writeErr, nil)
	if !called || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].GoalTitle != "goal" || !reflect.DeepEqual(page.GoalOptions, []string{"G-1"}) {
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
	_, err := s.db.Exec(`UPDATE sqlite_sequence SET seq=9007199254740992 WHERE name IN ('runs','decisions')`)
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
	for _, source := range []string{"metadata", "owner", "result"} {
		t.Run(source, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			ctx := context.Background()
			parent := decisionViewRun(t, s, ref, 1, 0)
			d := decisionViewRecord(t, s, parent, "valid")
			switch source {
			case "owner":
				_, err := s.db.Exec(`UPDATE decisions SET task_id='T-2' WHERE id=?`, d.Seq)
				designError(t, err, nil)
			case "metadata":
				_, err := s.db.Exec(`UPDATE decisions SET paths='broken' WHERE id=?`, d.Seq)
				designError(t, err, nil)
			case "result":
				r := decisionViewStart(t, s, d)
				designError(t, s.FinishRun(ctx, r.ID, "succeeded", "", `{"request_id":999,"verdict":"ok"}`, designAt()), nil)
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

func checkDecisionViewAnswerSources(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{"chat answer includes source entries in order and body", "chat"},
		{"deleted source turn keeps source_turn without source", "gone"},
		{"tell answer omits source and source_turn", "tell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			ref, run, d := decisionHistoryStart(t, s)
			q := decisionSourceQuestion(t, s, run, "source variant", d.Seq)
			r, _ := decisionHistoryReview(t, s, q, "human")
			var seq int64
			designError(t, s.db.QueryRow(`SELECT id FROM human_questions WHERE advisor_run=?`, r.ID).Scan(&seq), nil)
			var chat, qTurn, srcTurn, inputID int64
			const humanWords, interpBody = "정확도 위주로 가", "설계자 해석 본문"
			if tc.mode == "tell" {
				designError(t, s.Tell(ctx, ref, "직접 tell 답", "human"), nil)
			} else {
				var err error
				chat, qTurn, err = s.seedTaskQuestion(ctx, ref, seq, "", "sandbox", taskQuestionBody, at)
				designError(t, err, nil)
				turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{
					Text:        humanWords,
					Attachments: []DesignAttachment{{Name: "spec.txt", Mime: "text/plain", Data: []byte("s")}},
				}, at)
				designError(t, err, nil)
				srcTurn = turn.ID
				designRun := claimAnswerSourceTurn(t, s, chat, turn.ID, turn.EditVersion)
				inputID = completeTaskAnswer(t, s, turn.ID, designRun, seq, interpBody)
				designError(t, s.FinishRun(ctx, designRun, "succeeded", "", "{}", at), nil)
				if tc.mode == "gone" {
					_, err = s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id=?`, ref.GoalID)
					designError(t, err, nil)
					designError(t, s.DeleteDesignChat(ctx, chat), nil)
				}
			}
			v := decisionViewDetail(t, s, d)
			answers := v.Questions[0].Advice[0].HumanQuestion.Answers
			if len(answers) != 1 {
				t.Fatalf("answers=%+v", answers)
			}
			assertDecisionAnswerSource(t, tc.mode, answers[0], chat, seq, inputID, qTurn, srcTurn, humanWords, interpBody)
		})
	}
}

func assertDecisionAnswerSource(t *testing.T, mode string, got DecisionHumanAnswer, chat, seq, inputID, qTurn, srcTurn int64, humanWords, interpBody string) {
	t.Helper()
	raw, err := json.Marshal(got)
	designError(t, err, nil)
	var wire map[string]any
	designError(t, json.Unmarshal(raw, &wire), nil)
	want := DecisionHumanAnswer{InputID: got.InputID, Body: "직접 tell 답", At: got.At}
	wantHasSource, wantHasTurn := false, false
	if mode != "tell" {
		want.Body, want.SourceTurn, wantHasTurn = interpBody, strconv.FormatInt(srcTurn, 10), true
	}
	if mode == "chat" {
		wantHasSource = true
		want.Source = &AnswerSource{
			Chat: chat, Question: seq, Input: inputID, From: qTurn, To: srcTurn,
			Entries: []AnswerEntry{
				{Turn: qTurn, Role: "question", Text: taskQuestionBody},
				{Turn: srcTurn, Role: "human", Text: humanWords, Attachments: []string{"spec.txt"}},
				{Turn: srcTurn, Role: "designer", Text: "접수"},
			},
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s answer:\n got=%+v\nwant=%+v", mode, got, want)
	}
	_, hasSource := wire["source"]
	_, hasTurn := wire["source_turn"]
	if hasSource != wantHasSource || hasTurn != wantHasTurn {
		t.Fatalf("%s wire keys source=%v turn=%v raw=%s", mode, hasSource, hasTurn, raw)
	}
}
