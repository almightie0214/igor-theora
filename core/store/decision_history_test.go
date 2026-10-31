package store

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDecisionHistory(t *testing.T) {
	t.Run("direct responses questions search and prior attempts", checkDecisionHistoryLinks)
	t.Run("human answers displays and deleted rooms", checkDecisionHistoryHuman)
	t.Run("display links require completed actual Task", checkDecisionHistoryDisplay)
	t.Run("history shares the list and detail snapshot", checkDecisionHistorySnapshot)
	t.Run("decimal source and history identities", checkDecisionHistoryWire)
	for _, broken := range []string{"kind", "body", "question parent", "human source", "answer source", "response source", "question source", "SQL"} {
		t.Run(broken, func(t *testing.T) { checkDecisionHistoryError(t, broken) })
	}
}

func decisionHistoryStart(t *testing.T, s *Store) (graph.TaskRef, int64, Decision) {
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	d := decisionSourceRecord(t, s, run, "original", 0, 0)
	return ref, run, d
}

func decisionHistoryReview(t *testing.T, s *Store, q Event, verdict string) (Run, string) {
	ctx, at := context.Background(), designAt()
	r, err := s.StartAdvisor(ctx, q.RunID, q.Seq, "question", q.Payload, at)
	designError(t, err, nil)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":%q,"summary":"요약","instruction":"지시","reason":"사람 판단"}`, q.Seq, verdict)
	designError(t, s.FinishAdvisor(ctx, r.ID, "succeeded", "", result, Usage{}, at), nil)
	return r, result
}

func checkDecisionHistoryLinks(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, run, d := decisionHistoryStart(t, s)
	ctx, at := context.Background(), designAt()
	other := decisionSourceRecord(t, s, run, "other D", 0, 0)
	decisionSourceRecord(t, s, run, "same time and body", 0, 0)
	decisionSourceQuestion(t, s, run, "no reference", 0)
	decisionSourceQuestion(t, s, run, "other D question", other.Seq)
	decisionSourceQuestion(t, s, run, "linked first", d.Seq)
	decisionSourceRecord(t, s, run, "other response", other.Seq, 0)
	first := decisionSourceRecord(t, s, run, "first response", d.Seq, 0)
	decisionSourceRecord(t, s, run, "indirect response", first.Seq, 0)
	lane := advisorSourceLane(t, s, run, at)
	second := decisionSourceRecord(t, s, lane, "lane response", d.Seq, 0)
	decisionSourceRecord(t, s, decisionViewRun(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, 1, 0), "other task", 0, 0)
	designError(t, s.FinishRun(ctx, run, "failed", graph.GateFailed, "", Usage{}, at), nil)
	// This contract reads prior attempts independently of failure-choice execution.
	_, err := s.db.Exec(`UPDATE tasks SET status='ready',attempt=attempt+1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	next := startInputRun(t, s, ref)
	third := decisionSourceRecord(t, s, next, "prior response", d.Seq, 0)
	third.Choice, third.Reason = "Unique %_ RESPONSE", "response reason"
	// A different call records the searchable content through the real writer.
	third.CallID = "searchable"
	third, err = s.RecordDecision(ctx, third, at)
	designError(t, err, nil)
	lastQ := decisionSourceQuestion(t, s, next, "prior question", d.Seq)
	r, err := s.StartAdvisor(ctx, lastQ.RunID, lastQ.Seq, "question", lastQ.Payload, at)
	designError(t, err, nil)
	designError(t, s.FinishAdvisor(ctx, r.ID, "interrupted", graph.Interrupted, "{}", Usage{}, at), nil)
	decisionHistoryReview(t, s, lastQ, "answer")
	var input int64
	designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE source_question=?`, lastQ.Seq).Scan(&input), nil)
	decisionSourceDeliver(t, s, next, input)
	answerResponse := decisionSourceRecord(t, s, next, "question answer response", d.Seq, input)
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	v := decisionViewDetail(t, reader, d)
	if len(v.Responses) != 5 || v.Responses[0].Seq != fmt.Sprint(first.Seq) || v.Responses[1].Seq != fmt.Sprint(second.Seq) || v.Responses[3].Seq != fmt.Sprint(third.Seq) || v.ResponseStatus != "recorded" || v.QuestionStatus != "linked" {
		t.Fatalf("direct response order/status: %+v", v)
	}
	checkDecisionHistoryAnswerResponse(t, reader, d, answerResponse, input, v.Responses[4])
	if len(v.Questions) != 2 || v.Questions[1].Seq != fmt.Sprint(lastQ.Seq) || len(v.Questions[1].Advice) != 2 || v.Questions[1].Advice[0].Status != "error" || v.Questions[1].Advice[1].Status != "answer" {
		t.Fatalf("historical question advice: %+v", v.Questions)
	}
	page, err := reader.DecisionList(ctx, DecisionQuery{Goal: ref.GoalID, Task: ref.ID, Verdict: v.Verdict, Q: "unique %_ response", Page: 1})
	designError(t, err, nil)
	if page.Total != 2 || page.Rows[1] != v.DecisionRow {
		t.Fatal("response search did not use detail projection", page, v)
	}
	designError(t, reader.Close(), nil)
	reopened, err := Open(path)
	designError(t, err, nil)
	defer reopened.Close()
	if got := decisionViewDetail(t, reopened, d); !reflect.DeepEqual(got, v) {
		t.Fatal("reopen changed history", got, v)
	}
}

func checkDecisionHistoryAnswerResponse(t *testing.T, s *Store, original, response Decision, input int64, outgoing DecisionResponse) {
	if outgoing.Seq != fmt.Sprint(response.Seq) || outgoing.SourceInput != fmt.Sprint(input) {
		t.Fatal("question answer response source missing", outgoing)
	}
	incoming := decisionViewDetail(t, s, response)
	if incoming.SourceDecision != fmt.Sprint(original.Seq) || incoming.SourceInput != fmt.Sprint(input) {
		t.Fatal("incoming question answer reference missing", incoming)
	}
}

func decisionHistoryAnswer(t *testing.T, s *Store, chat, question int64) (int64, int64, int64) {
	ctx, at := context.Background(), designAt()
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "사람의 답"}, at)
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	_, err = s.ClaimDesignQueue(ctx, chat, turn.ID, turn.EditVersion, run, at)
	designError(t, err, nil)
	id, err := s.AnswerTaskChat(ctx, chat, turn.ID, run, question, "사람의 답", at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, turn.ID, run, "접수", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "{}", Usage{}, at), nil)
	return id, turn.ID, run
}

func checkDecisionHistoryHuman(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, run, d := decisionHistoryStart(t, s)
	ctx, at := context.Background(), designAt()
	q := decisionSourceQuestion(t, s, run, "chat question", d.Seq)
	r, _ := decisionHistoryReview(t, s, q, "human")
	var seq int64
	designError(t, s.db.QueryRow(`SELECT seq FROM events WHERE run_id=? AND json_type(payload,'$.human_question')='object'`, r.ID).Scan(&seq), nil)
	chat, display, err := s.PutTaskQuestion(ctx, ref, seq, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	id, _, _ := decisionHistoryAnswer(t, s, chat, seq)
	decisionSourceDeliver(t, s, run, id)
	response := decisionSourceRecord(t, s, run, "human response", d.Seq, id)
	q2 := decisionSourceQuestion(t, s, run, "tell question", d.Seq)
	decisionHistoryReview(t, s, q2, "human")
	designError(t, s.Tell(ctx, ref, "상세 tell 답", "human"), nil)
	// An ordinary room and a same-body unlinked question cannot supply a link.
	newDesignChat(t, s, "일반 방", at)
	plain := decisionSourceQuestion(t, s, run, "plain human", 0)
	decisionHistoryReview(t, s, plain, "human")
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	before := decisionViewSourceState(t, s, chat)
	v := decisionViewDetail(t, reader, d)
	_, err = reader.DecisionList(ctx, DecisionQuery{Page: 1})
	designError(t, err, nil)
	if !reflect.DeepEqual(before, decisionViewSourceState(t, s, chat)) {
		t.Fatal("history read wrote sources, state, room or inputs")
	}
	checkDecisionHistoryAnswers(t, s, v, seq, chat, display, id)
	gotResponse := decisionViewDetail(t, reader, response)
	if gotResponse.SourceDecision != fmt.Sprint(d.Seq) || gotResponse.SourceInput != fmt.Sprint(id) {
		t.Fatal("incoming source missing", gotResponse)
	}
	designError(t, s.FinishRun(ctx, run, "failed", graph.GateFailed, "", Usage{}, at), nil)
	// This contract reads prior attempts independently of failure-choice execution.
	_, err = s.db.Exec(`UPDATE tasks SET status='ready',attempt=attempt+1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	startInputRun(t, s, ref)
	if got := decisionViewDetail(t, reader, d); !reflect.DeepEqual(v, got) {
		t.Fatal("current unanswered reader cut prior history", got)
	}
	_, err = s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, chat), nil)
	after := decisionViewDetail(t, reader, d)
	h := after.Questions[0].Advice[0].HumanQuestion
	want := *v.Questions[0].Advice[0].HumanQuestion
	want.ChatID, want.TurnID = "", ""
	if after.TaskChat != "" || !reflect.DeepEqual(*h, want) {
		t.Fatal("room deletion removed canonical history", after)
	}
}

func checkDecisionHistoryAnswers(t *testing.T, s *Store, v DecisionView, seq, chat, display, id int64) {
	if len(v.Questions) != 2 {
		t.Fatal(v.Questions)
	}
	h := v.Questions[0].Advice[0].HumanQuestion
	if h == nil {
		t.Fatal("missing human question")
	}
	var body, atText, event, answerAt string
	designError(t, s.db.QueryRow(`SELECT payload,at FROM events WHERE seq=?`, seq).Scan(&body, &atText), nil)
	designError(t, s.db.QueryRow(`SELECT CAST(source_event AS TEXT),created_at FROM task_inputs WHERE id=?`, id).Scan(&event, &answerAt), nil)
	want := DecisionHumanQuestion{Seq: fmt.Sprint(seq), Body: body, At: atText, ChatID: fmt.Sprint(chat), TurnID: fmt.Sprint(display), Answers: []DecisionHumanAnswer{{InputID: fmt.Sprint(id), SourceEvent: event, Body: "사람의 답", At: answerAt}}}
	if !reflect.DeepEqual(*h, want) {
		t.Fatal("canonical chat answer changed", h, want)
	}
	tell := v.Questions[1].Advice[0].HumanQuestion
	if tell == nil {
		t.Fatal("missing tell question")
	}
	if !reflect.DeepEqual([]any{tell.ChatID, tell.TurnID, len(tell.Answers)}, []any{"", "", 1}) {
		t.Fatal("tell without display", tell)
	}
	if tell.Answers[0].Body != "상세 tell 답" {
		t.Fatal(tell.Answers)
	}
}

func checkDecisionHistoryDisplay(t *testing.T) {
	for _, change := range []string{
		`UPDATE design_turns SET delivery='queued' WHERE task_question_seq IS NOT NULL`,
		`UPDATE design_turns SET kind='' WHERE task_question_seq IS NOT NULL`,
		`UPDATE design_chats SET task_goal_id='',task_id=''`,
		`UPDATE design_chats SET task_id='b' WHERE task_goal_id='g'`,
	} {
		s := newStore(t)
		ref, run, d := decisionHistoryStart(t, s)
		q := decisionSourceQuestion(t, s, run, "display", d.Seq)
		r, _ := decisionHistoryReview(t, s, q, "human")
		var seq int64
		designError(t, s.db.QueryRow(`SELECT seq FROM events WHERE run_id=? AND json_type(payload,'$.human_question')='object'`, r.ID).Scan(&seq), nil)
		chat, turn, err := s.PutTaskQuestion(context.Background(), ref, seq, "", "sandbox", taskQuestionBody, designAt())
		designError(t, err, nil)
		if chat == 0 || turn == 0 {
			t.Fatal("missing display fixture")
		}
		_, err = s.db.Exec(change)
		designError(t, err, nil)
		v := decisionViewDetail(t, s, d)
		h := v.Questions[0].Advice[0].HumanQuestion
		if h == nil {
			t.Fatal("missing canonical question")
		}
		if !reflect.DeepEqual([]any{h.Seq, h.ChatID, h.TurnID, h.Answers}, []any{fmt.Sprint(seq), "", "", []DecisionHumanAnswer{}}) {
			t.Fatal("non-display or another room supplied a conversation link", change, h)
		}
	}
}

func checkDecisionHistorySnapshot(t *testing.T) {
	for _, list := range []bool{false, true} {
		s, path := newExecutionStore(t)
		ref, run, d := decisionHistoryStart(t, s)
		reader, err := OpenReadOnly(path)
		designError(t, err, nil)
		defer reader.Close()
		ctx := context.Background()
		var writeErr error
		called := false
		wrapGoalCardRead(t, reader, path, "SELECT r.id,r.status", func() {
			called = true
			_, writeErr = s.RecordDecision(ctx, Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "late", Situation: "late", Choice: "late", Reason: "late", SourceDecision: d.Seq}, designAt())
			if writeErr == nil {
				_, writeErr = s.RecordDecisionQuestion(ctx, run, "late question", "late", "context", d.Seq, designAt())
			}
		})
		if list {
			page, err := reader.DecisionList(ctx, DecisionQuery{Q: "late", Page: 1})
			designError(t, err, nil)
			if page.Total != 0 {
				t.Fatal("mixed list snapshot", page)
			}
		} else {
			v := decisionViewDetail(t, reader, d)
			if len(v.Responses) != 0 || len(v.Questions) != 0 {
				t.Fatal("mixed detail snapshot", v)
			}
		}
		designError(t, writeErr, nil)
		v := decisionViewDetail(t, reader, d)
		if !called || len(v.Responses) != 1 || len(v.Questions) != 1 {
			t.Fatal("next read missed history commit", v)
		}
	}
}

func checkDecisionHistoryWire(t *testing.T) {
	s := newStore(t)
	ref, run, _ := decisionHistoryStart(t, s)
	_, err := s.db.Exec(`UPDATE sqlite_sequence SET seq=9007199254740992 WHERE name IN ('runs','events'); INSERT OR REPLACE INTO sqlite_sequence(name,seq) VALUES('task_inputs',9007199254740992)`)
	designError(t, err, nil)
	d := decisionSourceRecord(t, s, run, "large", 0, 0)
	q := decisionSourceQuestion(t, s, run, "large question", d.Seq)
	input := decisionSourceInput(t, s, q, "question", "human")
	decisionSourceDeliver(t, s, run, input)
	response := decisionSourceRecord(t, s, run, "large response", d.Seq, input)
	data, err := json.Marshal(decisionViewDetail(t, s, d))
	designError(t, err, nil)
	var wire map[string]any
	designError(t, json.Unmarshal(data, &wire), nil)
	question := wire["questions"].([]any)[0].(map[string]any)
	human := question["advice"].([]any)[0].(map[string]any)["human_question"].(map[string]any)
	answer := human["answers"].([]any)[0].(map[string]any)
	r := wire["responses"].([]any)[0].(map[string]any)
	for key, value := range map[string]any{"question seq": question["seq"], "question run": question["run_id"], "human seq": human["seq"], "input": answer["input_id"], "event": answer["source_event"], "response seq": r["seq"], "source input": r["source_input"]} {
		text, ok := value.(string)
		id, err := strconv.ParseInt(text, 10, 64)
		if !ok || err != nil || id <= 0 {
			t.Fatal("not a decimal identity", key, value)
		}
	}
	if question["seq"] != fmt.Sprint(q.Seq) || r["seq"] != fmt.Sprint(response.Seq) || answer["input_id"] != fmt.Sprint(input) || r["source_input"] != fmt.Sprint(input) || ref.GoalID != wire["goal"] {
		t.Fatal("decimal identity rounded", string(data))
	}
	incoming, err := json.Marshal(decisionViewDetail(t, s, response))
	designError(t, err, nil)
	designError(t, json.Unmarshal(incoming, &wire), nil)
	if wire["source_decision"] != fmt.Sprint(d.Seq) || wire["source_input"] != fmt.Sprint(input) {
		t.Fatal(string(incoming))
	}
}

func checkDecisionHistoryError(t *testing.T, broken string) {
	s := newStore(t)
	_, run, d := decisionHistoryStart(t, s)
	ctx, at := context.Background(), designAt()
	q := decisionSourceQuestion(t, s, run, "question", d.Seq)
	child, err := s.StartAdvisor(ctx, run, q.Seq, "question", q.Payload, at)
	designError(t, err, nil)
	switch broken {
	case "kind", "body":
		kind, body := "decision", q.Payload
		if broken == "body" {
			kind, body = "question", "wrong"
		}
		payload, err := json.Marshal(map[string]any{"advisor_request": map[string]any{"id": q.Seq, "kind": kind, "body": body}})
		designError(t, err, nil)
		designError(t, s.AppendEvent(ctx, child.ID, "note", string(payload), at), nil)
	case "question parent":
		lane := advisorSourceLane(t, s, run, at)
		designError(t, s.AppendEvent(ctx, lane, "note", fmt.Sprintf(`{"source_decision":%d,"advisor_question":"lane question","context":"context"}`, d.Seq), at), nil)
	case "human source":
		designError(t, s.FinishRun(ctx, child.ID, "succeeded", "", fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"summary","instruction":"instruction","reason":"reason"}`, q.Seq), Usage{}, at), nil)
	case "answer source":
		decisionHistoryReview(t, s, q, "human")
		_, err := s.db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_question) SELECT 'g','a','human_answer','broken',?,seq FROM events WHERE run_id=? AND json_type(payload,'$.human_question')='object'`, timestamp(at), child.ID)
		designError(t, err, nil)
	case "response source":
		bad := d
		bad.CallID, bad.SourceDecision, bad.SourceInput = "broken", d.Seq, 999999
		payload, err := json.Marshal(map[string]any{"decision": bad})
		designError(t, err, nil)
		designError(t, s.AppendEvent(ctx, run, "note", string(payload), at), nil)
	case "question source":
		designError(t, s.AppendEvent(ctx, run, "note", fmt.Sprintf(`{"source_decision":%d,"advisor_question":[]}`, d.Seq), at), nil)
	case "SQL":
		decisionHistoryReview(t, s, q, "human")
		_, err := s.db.Exec(`DROP TABLE task_inputs`)
		designError(t, err, nil)
	}
	if _, err := s.DecisionDetail(ctx, d.Seq); err == nil {
		t.Fatal("broken history became empty detail", broken)
	}
	if _, err := s.DecisionList(ctx, DecisionQuery{Page: 1}); err == nil {
		t.Fatal("broken history became successful list", broken)
	}
}
