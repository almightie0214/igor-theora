package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskInputDelivery(t *testing.T) {
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"before run, request boundary and new attempt", checkInputRequestBoundary},
		{"request and consumption rollback", checkInputRequestRollback},
		{"reopen retains committed request and delivery", checkInputRequestReopen},
		{"durable stop rejects request and retains inputs", checkInputRequestStopped},
		{"question and answer event identity in pending and history", checkInputQuestionSources},
		{"chat answer source projection variants", checkInputChatAnswerProjection},
		{"decision identity in directives and linked human answers", checkInputDecisionSources},
		{"pending display states and request delivery identities", checkInputDisplayStates},
		{"pending display chat answer sources and board metadata", checkInputDisplayAnswerSources},
		{"pending display read errors", checkInputDisplayErrors},
		{"release task inputs by run list", checkReleaseTaskInputsList},
	} {
		t.Run(row.name, row.check)
	}
}

func startInputRun(t *testing.T, s *Store, ref graph.TaskRef) int64 {
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: task.Attempt, Round: 1, Stage: "implement", StartedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func activeInputStore(t *testing.T, s *Store) graph.TaskRef {
	ref := addTasks(t, s)
	return ref
}

func inputIDs(t *testing.T, s *Store, run int64, bodies []string) []int64 {
	inputs, err := s.PendingTaskInputs(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(inputs))
	ids := make([]int64, 0, len(inputs))
	for _, input := range inputs {
		got = append(got, input.Body)
		ids = append(ids, input.ID)
		if input.Kind != "tell" {
			t.Fatalf("kind: %q", input.Kind)
		}
	}
	if !reflect.DeepEqual(got, bodies) {
		t.Fatalf("pending: %v; want %v", got, bodies)
	}
	return ids
}

func checkInputRequestBoundary(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "first", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM runs`, 0)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ids := inputIDs(t, s, run, []string{"first"})
	if err := s.Tell(ctx, ref, "after snapshot", "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTaskRequest(ctx, run, `{"Items":[{"role":"user","content":[{"type":"input_text","text":"first"}]}]}`, ids, time.Now()); err != nil {
		t.Fatal(err)
	}
	inputIDs(t, s, run, []string{"after snapshot"})
	if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, `{}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted})
	moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "test"})
	if err := s.Reopen(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	next := startInputRun(t, s, ref)
	inputIDs(t, s, next, []string{"after snapshot"})
	if err := s.AppendTaskRequest(ctx, run, `{}`, nil, time.Now()); err == nil {
		t.Fatal("closed implementation accepted request")
	}
}

func checkInputRequestRollback(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "queued", "human"); err != nil {
		t.Fatal(err)
	}
	ids := inputIDs(t, s, run, []string{"queued"})
	for _, trigger := range []string{
		`CREATE TRIGGER reject_delivery BEFORE INSERT ON events WHEN NEW.kind='model_request' BEGIN SELECT RAISE(ABORT,'request failure'); END`,
		`CREATE TRIGGER reject_delivery BEFORE UPDATE ON task_inputs BEGIN SELECT RAISE(ABORT,'consumption failure'); END`,
	} {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err == nil {
			t.Fatal("accepted rejected write")
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 0)
		inputIDs(t, s, run, []string{"queued"})
		if _, err := s.db.Exec(`DROP TRIGGER reject_delivery`); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Tell(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, "other task", "human"); err != nil {
		t.Fatal(err)
	}
	var otherID int64
	if err := s.db.QueryRow(`SELECT id FROM task_inputs WHERE task_id='b'`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]int64{{ids[0], ids[0]}, {ids[0], -1}, {ids[0], otherID}} {
		if err := s.AppendTaskRequest(ctx, run, `{}`, bad, time.Now()); err == nil {
			t.Fatal("accepted duplicate, missing or other Task input")
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 0)
		inputIDs(t, s, run, []string{"queued"})
	}
	if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTaskRequest(ctx, run, `{}`, ids, time.Now()); err == nil {
		t.Fatal("consumed input accepted twice")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 1)
}

func checkInputRequestStopped(t *testing.T) {
	for _, row := range []struct {
		name, change string
	}{
		{"deselected", `execution_selected=0`},
		{"user stop", `status='paused',pause_reason='user_stop'`},
		{"not running", `status='blocked'`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref := activeInputStore(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			run := startInputRun(t, s, ref)
			ctx := context.Background()
			if err := s.Tell(ctx, ref, "queued before stop", "human"); err != nil {
				t.Fatal(err)
			}
			ids := inputIDs(t, s, run, []string{"queued before stop"})
			before, err := s.Events(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE tasks SET ` + row.change + ` WHERE goal_id='g' AND id='a'`); err != nil {
				t.Fatal(err)
			}
			for _, included := range [][]int64{ids, nil} {
				if err := s.AppendTaskRequest(ctx, run, `{}`, included, time.Now()); !errors.Is(err, ErrTaskInputStopped) {
					t.Fatalf("stopped request: %v", err)
				}
				after, err := s.Events(ctx, run)
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Fatalf("stopped request changed events: %v %v", after, err)
				}
				inputIDs(t, s, run, []string{"queued before stop"})
			}
			if _, err := s.db.Exec(`UPDATE tasks SET status='running',execution_selected=1 WHERE goal_id='g' AND id='a'`); err != nil {
				t.Fatal(err)
			}
			if err := s.AppendTaskRequest(ctx, run, `{}`, nil, time.Now()); err != nil {
				t.Fatalf("selected empty request: %v", err)
			}
			inputIDs(t, s, run, []string{"queued before stop"})
			inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE kind='model_request'`, 1)
		})
	}
}

func checkInputRequestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inputs.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	ctx := context.Background()
	if err := s.Tell(ctx, ref, "durable", "human"); err != nil {
		t.Fatal(err)
	}
	ids := inputIDs(t, s, run, []string{"durable"})
	const payload = `{"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"durable"}]}}]}`
	if err := s.AppendTaskRequest(ctx, run, payload, ids, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	inputIDs(t, s, run, []string{})
	events, err := s.Events(ctx, run)
	if err != nil || len(events) != 1 || events[0].Kind != "model_request" {
		t.Fatalf("committed request unavailable: %+v %v", events, err)
	}
	var fields, want map[string]json.RawMessage
	designError(t, json.Unmarshal([]byte(events[0].Payload), &fields), nil)
	designError(t, json.Unmarshal([]byte(payload), &want), nil)
	if string(fields["Inputs"]) != fmt.Sprintf(`[{"id":%d,"kind":"tell","question":0}]`, ids[0]) {
		t.Fatalf("durable inputs: %s", fields["Inputs"])
	}
	delete(fields, "Inputs")
	if !reflect.DeepEqual(fields, want) {
		t.Fatal("request content changed", fields, want)
	}
}

func checkInputQuestionSources(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx := context.Background()
	var parent int64
	designError(t, s.db.QueryRow(`SELECT parent_run FROM runs WHERE id=(SELECT advisor_run FROM human_questions WHERE id=?)`, f.question).Scan(&parent), nil)
	q, err := s.RecordDecisionQuestion(ctx, parent, "choose-account", "Choose an account", "", 0, designAt())
	designError(t, err, nil)
	source, body := q.Seq, q.Payload
	child, err := s.StartAdvisor(ctx, parent, source, "question", body, designAt())
	designError(t, err, nil)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"Choose account","instruction":"Tell the account","reason":"Human owns the account"}`, source)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, designAt()), nil)
	var later int64
	designError(t, s.db.QueryRow(`SELECT id FROM human_questions WHERE advisor_run=?`, child.ID).Scan(&later), nil)
	completeTaskAnswer(t, s, f.turn, f.run, later, "account B")
	designError(t, s.Tell(ctx, f.ref, "choice A", "human"), nil)
	pending, err := s.PendingTaskInputs(ctx, parent)
	designError(t, err, nil)
	history, err := s.TaskInputHistory(ctx, f.ref)
	designError(t, err, nil)
	if len(pending) != 2 || !reflect.DeepEqual(pending, history) {
		t.Fatal("pending/history source mismatch", pending, history)
	}
	for n, row := range []struct {
		question int64
		text     string
		chat     bool
	}{{later, "account B", true}, {f.question, "choice A", false}} {
		var run int64
		var summary, reason, instruction string
		var turn sql.NullInt64
		designError(t, s.db.QueryRow(`SELECT q.advisor_run,q.summary,q.reason,q.instruction,i.source_turn FROM task_inputs i JOIN human_questions q ON q.id=i.source_question WHERE i.id=?`, pending[n].ID).Scan(&run, &summary, &reason, &instruction, &turn), nil)
		wants := []string{fmt.Sprintf("Human question %d (run %d):", row.question, run), summary, reason, instruction}
		if row.chat {
			wants = append(wants,
				fmt.Sprintf(`Answer source: Goal chat %d, turns %d..%d (Task input %d). The human's words are not in this input; read them with read_goal_chat {"input": %d}. Only the human's words decide.`, f.chat, turn.Int64, turn.Int64, pending[n].ID, pending[n].ID),
				"Designer interpretation (not a human decision; anything absent from the human's words is undecided):\n"+row.text,
			)
		} else {
			wants = append(wants, fmt.Sprintf("Answer source input %d:", pending[n].ID), "Human answer:\n"+row.text)
		}
		for _, want := range wants {
			if !strings.Contains(pending[n].Body, want) || pending[n].Kind != "human_answer" {
				t.Errorf("input lost %q: %s", want, pending[n].Body)
			}
		}
		if row.chat && (strings.Contains(pending[n].Body, "Human answer:") || strings.Contains(pending[n].Body, "確定した回答")) {
			t.Errorf("chat answer exposed human label or turn text: %s", pending[n].Body)
		}
	}
	checkInputSourcePlan(t, s)
}

func checkInputChatAnswerProjection(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{"chat answer with question turn range", "chat"},
		{"chat answer with deleted source turn", "gone"},
		{"tell human answer keeps human label", "tell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ctx := t.Context()
			ref, run, question := humanQuestionTask(t, s)
			const humanWords = "정확도 위주로 가"
			const body = "설계자 해석 본문"
			inputID, chat, qTurn, srcTurn := seedInputProjectionCase(t, s, ref, question, tc.mode, humanWords, body)
			pending, err := s.PendingTaskInputs(ctx, run)
			designError(t, err, nil)
			history, err := s.TaskInputHistory(ctx, ref)
			designError(t, err, nil)
			if len(pending) != 1 || !reflect.DeepEqual(pending, history) {
				t.Fatalf("pending/history mismatch: pending=%+v history=%+v", pending, history)
			}
			wants, forbids := expectedInputProjection(tc.mode, chat, qTurn, srcTurn, inputID, humanWords, body)
			assertInputProjection(t, pending[0].Body, wants, forbids)
		})
	}
}

func seedInputProjectionCase(t *testing.T, s *Store, ref graph.TaskRef, question int64, mode, humanWords, body string) (inputID, chat, qTurn, srcTurn int64) {
	t.Helper()
	ctx, at := t.Context(), designAt()
	if mode == "tell" {
		designError(t, s.Tell(ctx, ref, humanWords, "human"), nil)
		designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE source_question=?`, question).Scan(&inputID), nil)
		return inputID, 0, 0, 0
	}
	var err error
	chat, qTurn, err = s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: humanWords}, at)
	designError(t, err, nil)
	srcTurn = turn.ID
	designRun := claimAnswerSourceTurn(t, s, chat, turn.ID, turn.EditVersion)
	inputID = completeTaskAnswer(t, s, turn.ID, designRun, question, body)
	designError(t, s.FinishRun(ctx, designRun, "succeeded", "", "", at), nil)
	if mode == "gone" {
		_, err = s.db.Exec(`DELETE FROM design_turns WHERE id=?`, srcTurn)
		designError(t, err, nil)
	}
	return inputID, chat, qTurn, srcTurn
}

func expectedInputProjection(mode string, chat, qTurn, srcTurn, inputID int64, humanWords, body string) (wants, forbids []string) {
	const interp = "Designer interpretation (not a human decision; anything absent from the human's words is undecided):\n"
	switch mode {
	case "chat":
		return []string{
			fmt.Sprintf(`Answer source: Goal chat %d, turns %d..%d (Task input %d). The human's words are not in this input; read them with read_goal_chat {"input": %d}. Only the human's words decide.`, chat, qTurn, srcTurn, inputID, inputID),
			interp + body,
		}, []string{"Human answer:", humanWords}
	case "gone":
		return []string{
			fmt.Sprintf("Answer source: Goal chat turn %d is no longer stored (Task input %d); the human's words are unavailable. Treat the interpretation as undecided and ask again if needed.", srcTurn, inputID),
			interp + body,
		}, []string{"Human answer:", "read_goal_chat", humanWords}
	default:
		return []string{fmt.Sprintf("Answer source input %d:", inputID), "Human answer:\n" + humanWords}, []string{"Designer interpretation", "read_goal_chat"}
	}
}

func assertInputProjection(t *testing.T, got string, wants, forbids []string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("projection missing %q:\n%s", want, got)
		}
	}
	for _, forbid := range forbids {
		if strings.Contains(got, forbid) {
			t.Errorf("projection leaked %q:\n%s", forbid, got)
		}
	}
}

func checkInputDecisionSources(t *testing.T) {
	for _, kind := range []string{"parent directive", "lane directive", "tell answer", "chat answer", "reviewer answer"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			ref := activeInputStore(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			run := startInputRun(t, s, ref)
			origin := run
			if kind == "lane directive" {
				origin = advisorSourceLane(t, s, run, designAt())
			}
			d := advisorSourceDecision(t, s, origin, designAt())
			raw := inputDecisionMessage(t, s, ref, run, d, kind)
			before := goalUpdateSnapshot(t, s)
			ctx := context.Background()
			pending, err := s.PendingTaskInputs(ctx, run)
			designError(t, err, nil)
			history, err := s.TaskInputHistory(ctx, ref)
			designError(t, err, nil)
			if len(pending) != 1 || !reflect.DeepEqual(pending, history) {
				t.Fatal("pending/history mismatch", pending, history)
			}
			input := pending[0]
			for _, want := range []string{fmt.Sprintf("decision D%d / input %d", d.Seq, input.ID), raw} {
				if !strings.Contains(input.Body, want) {
					t.Errorf("input lost %q: %s", want, input.Body)
				}
			}
			if kind == "lane directive" && !strings.Contains(input.Body, fmt.Sprintf("lane run %d", origin)) {
				t.Fatal("lane identity lost", input.Body)
			}
			if before != goalUpdateSnapshot(t, s) {
				t.Fatal("projection changed source state")
			}
			questions, err := s.HumanQuestions(ctx, ref)
			designError(t, err, nil)
			if len(questions) != 0 {
				t.Fatal("accepted answer did not resolve question", questions)
			}
			if err := s.AppendTaskRequest(ctx, run, `{}`, []int64{input.ID}, designAt()); err != nil {
				t.Fatal(err)
			}
			var body string
			var delivered int64
			designError(t, s.db.QueryRow(`SELECT body,delivered_run FROM task_inputs WHERE id=?`, input.ID).Scan(&body, &delivered), nil)
			if body != raw || delivered != run {
				t.Fatal("delivery changed original input", body, delivered)
			}
			after, err := s.TaskInputHistory(ctx, ref)
			designError(t, err, nil)
			if !reflect.DeepEqual(after, history) {
				t.Fatal("delivery changed history", after, history)
			}
			inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE delivered_run IS NULL`, 0)
		})
	}
}

func inputDecisionMessage(t *testing.T, s *Store, ref graph.TaskRef, run int64, d Event, kind string) string {
	ctx, at := context.Background(), designAt()
	source, requestKind, verdict := d, "decision", "redirect"
	if strings.HasSuffix(kind, "answer") {
		var err error
		source, err = s.RecordDecisionQuestion(ctx, run, "linked-question", "Which?", "Context", d.Seq, at)
		designError(t, err, nil)
		requestKind, verdict = "question", "human"
		if kind == "reviewer answer" {
			verdict = "answer"
		}
	}
	child, err := s.StartAdvisor(ctx, source.RunID, source.Seq, requestKind, source.Payload, at)
	designError(t, err, nil)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":%q,"summary":"Choice","instruction":"Choose B","reason":"Human owns this"}`, source.Seq, verdict)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, at), nil)
	if requestKind == "decision" || verdict == "answer" {
		return result
	}
	var question int64
	designError(t, s.db.QueryRow(`SELECT id FROM human_questions WHERE advisor_run=?`, child.ID).Scan(&question), nil)
	if kind == "tell answer" {
		designError(t, s.Tell(ctx, ref, "Choice B", "human"), nil)
	} else {
		chat, _, err := s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
		designError(t, err, nil)
		turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "Choice B"}, at)
		designError(t, err, nil)
		designRun, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
		designError(t, err, nil)
		_, err = s.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, designRun, at)
		designError(t, err, nil)
		completeTaskAnswer(t, s, turn.ID, designRun, question, "Choice B")
	}
	return "Choice B"
}

func checkInputDisplayStates(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, run, question := humanQuestionTask(t, s)
	ctx, at := t.Context(), designAt()
	_, err := s.db.Exec(`UPDATE tasks SET execution_selected=1 WHERE goal_id='g' AND id='a'`)
	designError(t, err, nil)
	for _, input := range []struct {
		ref  graph.TaskRef
		body string
	}{
		{ref, "raw answer"}, {ref, "raw directive"}, {graph.TaskRef{GoalID: "g", ID: "b"}, "other task"},
	} {
		designError(t, s.Tell(ctx, input.ref, input.body, "human"), nil)
	}
	_, err = s.db.Exec(`UPDATE task_inputs SET created_at=?`, timestamp(at))
	designError(t, err, nil)
	want := map[string][]TaskInputState{
		"g/a": {{ID: 1, Kind: "human_answer", Question: question, At: at}, {ID: 2, Kind: "tell", At: at}},
		"g/b": {{ID: 3, Kind: "tell", At: at}},
	}
	statements := wrapWriterWait(t, s, path, nil, nil)
	*statements = 0
	got, err := s.PendingTaskInputsByTask(ctx)
	if err != nil || *statements != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata=%+v err=%v statements=%d; want=%+v", got, err, *statements, want)
	}
	detail, err := s.TaskPendingInputs(ctx, ref)
	designError(t, err, nil)
	wantDetail := append([]TaskInputState{}, want["g/a"]...)
	wantDetail[0].Body, wantDetail[1].Body = "raw answer", "raw directive"
	if !reflect.DeepEqual(detail, wantDetail) {
		t.Fatalf("raw detail=%+v; want=%+v", detail, wantDetail)
	}
	checkInputRequestMetadata(t, s, run, question)
	delete(want, "g/a")
	got, err = s.PendingTaskInputsByTask(ctx)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("after delivery=%+v err=%v; want=%+v", got, err, want)
	}
	detail, err = s.TaskPendingInputs(ctx, ref)
	if err != nil || detail == nil || len(detail) != 0 {
		t.Fatalf("delivered detail=%+v err=%v", detail, err)
	}
	designError(t, s.ReleaseTaskInputs(ctx, []int64{run}), nil)
	want["g/a"] = []TaskInputState{{ID: 1, Kind: "human_answer", Question: question, At: at}, {ID: 2, Kind: "tell", At: at}}
	got, err = s.PendingTaskInputsByTask(ctx)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("released=%+v err=%v; want=%+v", got, err, want)
	}
}

func checkInputRequestMetadata(t *testing.T, s *Store, run, question int64) {
	t.Helper()
	ctx, at := t.Context(), designAt()
	const payload = `{"Keep":0,"Items":[{"text":"# Task input 1"}],"Append":[{"text":"# Task input 3"}]}`
	designError(t, s.AppendTaskRequest(ctx, run, payload, []int64{2, 1}, at), nil)
	designError(t, s.AppendTaskRequest(ctx, run, payload, nil, at), nil)
	events, err := s.Events(ctx, run, "model_request")
	if err != nil || len(events) != 2 {
		t.Fatalf("requests=%+v err=%v", events, err)
	}
	var fields map[string]json.RawMessage
	designError(t, json.Unmarshal([]byte(events[0].Payload), &fields), nil)
	if string(fields["Inputs"]) != fmt.Sprintf(`[{"id":1,"kind":"human_answer","question":%d},{"id":2,"kind":"tell","question":0}]`, question) {
		t.Fatalf("request Inputs=%s", fields["Inputs"])
	}
	if events[1].Payload != payload {
		t.Fatalf("input-free request changed: %s", events[1].Payload)
	}
}

func checkInputDisplayErrors(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	for _, invalid := range []graph.TaskRef{{}, {GoalID: "g"}, {ID: "a"}} {
		if _, err := s.TaskPendingInputs(t.Context(), invalid); err == nil {
			t.Fatal("accepted incomplete Task", invalid)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.PendingTaskInputsByTask(ctx); err == nil {
		t.Fatal("canceled board read succeeded")
	}
	if _, err := s.TaskPendingInputs(ctx, ref); err == nil {
		t.Fatal("canceled detail read succeeded")
	}
	designError(t, s.Tell(t.Context(), ref, "body", "human"), nil)
	_, err := s.db.Exec(`UPDATE task_inputs SET created_at='invalid'`)
	designError(t, err, nil)
	if _, err := s.PendingTaskInputsByTask(t.Context()); err == nil {
		t.Fatal("invalid reception time accepted")
	}
}

func checkInputSourcePlan(t *testing.T, s *Store) {
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN ` + taskInputProjection + `WHERE i.goal_id='g' AND i.task_id='a' ORDER BY i.id`)
	designError(t, err, nil)
	defer rows.Close()
	var plans strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var plan string
		designError(t, rows.Scan(&id, &parent, &unused, &plan), nil)
		fmt.Fprintln(&plans, plan)
	}
	designError(t, rows.Err(), nil)
	for _, want := range []string{
		"SEARCH q USING INTEGER PRIMARY KEY",
		"SEARCH answer USING INTEGER PRIMARY KEY",
		"SEARCH qturn USING INDEX task_chat_question",
	} {
		if !strings.Contains(plans.String(), want) {
			t.Errorf("plan missing %q: %s", want, plans.String())
		}
	}
}

func checkReleaseTaskInputsList(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	ctx, at := t.Context(), designAt()
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	var runs []int64
	for _, body := range []string{"one", "two", "three"} {
		run := startInputRun(t, s, ref)
		designError(t, s.Tell(ctx, ref, body, "human"), nil)
		ids := inputIDs(t, s, run, []string{body})
		designError(t, s.AppendTaskRequest(ctx, run, `{}`, ids, at), nil)
		designError(t, s.FinishRun(ctx, run, "interrupted", graph.Interrupted, `{}`, at), nil)
		runs = append(runs, run)
	}
	probe := startInputRun(t, s, ref)
	inputIDs(t, s, probe, []string{})
	designError(t, s.ReleaseTaskInputs(ctx, nil), nil)
	designError(t, s.ReleaseTaskInputs(ctx, []int64{}), nil)
	inputIDs(t, s, probe, []string{})
	designError(t, s.ReleaseTaskInputs(ctx, runs[:2]), nil)
	inputIDs(t, s, probe, []string{"one", "two"})
	designError(t, s.ReleaseTaskInputs(ctx, runs[:2]), nil)
	inputIDs(t, s, probe, []string{"one", "two"})
	designError(t, s.ReleaseTaskInputs(ctx, []int64{runs[2], runs[2], 999999}), nil)
	inputIDs(t, s, probe, []string{"one", "two", "three"})
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.ReleaseTaskInputs(canceled, runs[:1]); err == nil {
		t.Fatal("canceled release succeeded")
	}
}

func checkInputDisplayAnswerSources(t *testing.T) {
	for _, mode := range []string{"chat", "gone", "tell"} {
		t.Run(mode, func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx := t.Context()
			ref, _, question := humanQuestionTask(t, s)
			const humanWords, body = "정확도 위주로 가", "설계자 해석 본문"
			inputID, chat, qTurn, srcTurn := seedInputProjectionCase(t, s, ref, question, mode, humanWords, body)
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			board, err := s.PendingTaskInputsByTask(ctx)
			designError(t, err, nil)
			wantBoard := map[string][]TaskInputState{"g/a": {{ID: inputID, Kind: "human_answer", Question: question, At: board["g/a"][0].At}}}
			if *statements != 1 || !reflect.DeepEqual(board, wantBoard) {
				t.Fatalf("board metadata=%+v statements=%d", board, *statements)
			}
			detail, err := s.TaskPendingInputs(ctx, ref)
			designError(t, err, nil)
			want := TaskInputState{ID: inputID, Kind: "human_answer", Question: question, At: board["g/a"][0].At, Body: humanWords}
			if mode != "tell" {
				want.Body, want.SourceTurn = body, srcTurn
			}
			if mode == "chat" {
				want.Source = &AnswerSource{
					Chat: chat, Question: question, Input: inputID, From: qTurn, To: srcTurn,
					Entries: []AnswerEntry{
						{Turn: qTurn, Role: "question", Text: taskQuestionBody},
						{Turn: srcTurn, Role: "human", Text: humanWords},
						{Turn: srcTurn, Role: "designer", Text: "접수"},
					},
				}
			}
			if !reflect.DeepEqual(detail, []TaskInputState{want}) {
				t.Fatalf("%s pending:\n got=%+v\nwant=%+v", mode, detail, []TaskInputState{want})
			}
		})
	}
}
