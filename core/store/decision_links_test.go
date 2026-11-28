package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDecisionSources(t *testing.T) {
	t.Run("committed references and call identity survive reopen", checkDecisionSourceDurable)
	t.Run("delivered decision instructions and linked human answers", checkDecisionSourceInputs)
	t.Run("same task parent lane and prior attempt", checkDecisionSourceScope)
	t.Run("invalid references leave no events", checkDecisionSourceReject)
	t.Run("insert failure rolls back both writers", checkDecisionSourceRollback)
	t.Run("question answer chain rejects forged sources", checkDecisionSourceQuestionReject)
	t.Run("SQL and cancellation remain storage errors", checkDecisionSourceFailures)
}

func decisionSourceRecord(t *testing.T, s *Store, run int64, call string, source, input int64) Decision {
	ctx := context.Background()
	owner, err := scanRun(s.db.QueryRowContext(ctx, attributedRunsSQL("r.*")+"SELECT "+runColumns+" FROM attributed_runs WHERE id=?", run))
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RecordDecision(ctx, Decision{RunID: run, Goal: owner.GoalID, Task: owner.TaskID, Attempt: owner.Attempt, Round: owner.Round, Lane: owner.ParentRun != 0, CallID: call, Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: source, SourceInput: input}, designAt())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func decisionSourceInput(t *testing.T, s *Store, source Event, kind, outcome string) int64 {
	ctx := context.Background()
	child, err := s.StartAdvisor(ctx, source.RunID, source.Seq, kind, source.Payload, designAt())
	if err != nil {
		t.Fatal(err)
	}
	status, result := "succeeded", fmt.Sprintf(`{"request_id":%d,"verdict":%q,"summary":"요약","instruction":"지시","reason":"사람 판단"}`, source.Seq, outcome)
	failure := graph.Failure("")
	if outcome == "error" {
		status, failure = "failed", graph.ProviderUnavailable
		result = fmt.Sprintf(`{"request_id":%d,"error":"provider unavailable"}`, source.Seq)
	}
	if err := s.FinishAdvisor(ctx, child.ID, status, failure, result, designAt()); err != nil {
		t.Fatal(err)
	}
	var id int64
	if outcome == "human" {
		var ref graph.TaskRef
		if err := s.db.QueryRow(runTaskSQL("?"), source.RunID).Scan(&ref.GoalID, &ref.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.Tell(ctx, ref, "사람의 답", "human"); err != nil {
			t.Fatal(err)
		}
		err = s.db.QueryRow(`SELECT id FROM task_inputs WHERE kind='human_answer' AND source_question=(SELECT id FROM human_questions WHERE advisor_run=?)`, child.ID).Scan(&id)
	} else {
		err = s.db.QueryRow(`SELECT id FROM task_inputs WHERE source_run=?`, child.ID).Scan(&id)
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func decisionSourceQuestion(t *testing.T, s *Store, run int64, call string, source int64) Event {
	q, err := s.RecordDecisionQuestion(context.Background(), run, call, "어느 방향인가?", "판단 맥락", source, designAt())
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func decisionSourceDeliver(t *testing.T, s *Store, run int64, ids ...int64) {
	if err := s.AppendTaskRequest(context.Background(), run, `{"Items":[]}`, ids, designAt()); err != nil {
		t.Fatal(err)
	}
}

func checkDecisionSourceDurable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sources.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	d := advisorSourceDecision(t, s, run, designAt())
	linked := decisionSourceQuestion(t, s, run, "source-question", d.Seq)
	input := decisionSourceInput(t, s, linked, "question", "answer")
	decisionSourceDeliver(t, s, run, input)
	before, err := s.TaskInputHistory(ctx, ref)
	designError(t, err, nil)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	response := decisionSourceRecord(t, other, run, "response", d.Seq, input)
	question := decisionSourceQuestion(t, other, run, "question", d.Seq)
	checkDecisionSourceJSON(t, s, ref, response, question)
	if err := other.Close(); err != nil {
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
	again, err := s.RecordDecision(ctx, response, designAt().Add(time.Hour))
	if err != nil || !reflect.DeepEqual(again, response) {
		t.Fatal("재열기 뒤 응답 멱등", again, response, err)
	}
	q, err := s.RecordDecisionQuestion(ctx, run, "question", "어느 방향인가?", "판단 맥락", d.Seq, designAt().Add(time.Hour))
	if err != nil || q != question {
		t.Fatal("재열기 뒤 질문 멱등", q, question, err)
	}
	checkDecisionSourceJSON(t, s, ref, response, question)
	after, err := s.TaskInputHistory(ctx, ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("재Open/멱등 처리 뒤 원 답 변경", after)
	}
	originalQuestion, err := decisionSourceStored(t, s, linked.RunID, linked.Seq, "question")
	designError(t, err, nil)
	if originalQuestion != linked {
		t.Fatal("원 질문 변경", originalQuestion)
	}
	checkDecisionSourceUnlinked(t, s, run, d)
	checkDecisionSourceIdentity(t, s, response, question)
	original, err := decisionSourceStored(t, s, d.RunID, d.Seq, "decision")
	if err != nil || original != d {
		t.Fatal("원 D 변경", original, d, err)
	}
}

func checkDecisionSourceJSON(t *testing.T, s *Store, ref graph.TaskRef, d Decision, q Event) {
	event, err := decisionSourceStored(t, s, d.RunID, d.Seq, "decision")
	if err != nil {
		t.Fatal(err)
	}
	var note map[string]json.RawMessage
	var response map[string]any
	if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(note["decision"], &response); err != nil {
		t.Fatal(err)
	}
	if response["source_decision"] != float64(d.SourceDecision) || response["source_input"] != float64(d.SourceInput) {
		t.Fatal("응답 JSON 원천", response)
	}
	var question map[string]any
	if err := json.Unmarshal([]byte(q.Payload), &question); err != nil {
		t.Fatal(err)
	}
	if question["source_decision"] != float64(d.SourceDecision) {
		t.Fatal("질문 JSON 원천", question)
	}
	decisions, err := s.Decisions(context.Background(), ref)
	if err != nil || len(decisions) == 0 || decisions[len(decisions)-1].SourceInput != d.SourceInput || decisions[len(decisions)-1].SourceDecision != d.SourceDecision {
		t.Fatal("별도 연결의 commit 조회", decisions, err)
	}
}

func checkDecisionSourceUnlinked(t *testing.T, s *Store, run int64, d Event) {
	ctx := context.Background()
	q, err := s.RecordDecisionQuestion(ctx, run, "unlinked", "일반 질문", "맥락", 0, designAt())
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.RecordDecisionQuestion(ctx, run, "unlinked", "일반 질문", "맥락", 0, designAt())
	if err != nil || again != q {
		t.Fatal("무참조 질문은 기존 호출과 같은 원문/신원이어야 함", again, q, err)
	}
	for _, payload := range []string{d.Payload, q.Payload} {
		var note map[string]any
		if err := json.Unmarshal([]byte(payload), &note); err != nil {
			t.Fatal(err)
		}
		if decision, ok := note["decision"].(map[string]any); ok {
			note = decision
		}
		if _, ok := note["source_decision"]; ok {
			t.Fatal("무참조 JSON에 source_decision 존재", note)
		}
		if _, ok := note["source_input"]; ok {
			t.Fatal("무참조 JSON에 source_input 존재", note)
		}
	}
}

func checkDecisionSourceIdentity(t *testing.T, s *Store, d Decision, q Event) {
	ctx := context.Background()
	second := decisionSourceRecord(t, s, d.RunID, "second", 0, 0)
	otherEvent, err := decisionSourceStored(t, s, second.RunID, second.Seq, "decision")
	if err != nil {
		t.Fatal(err)
	}
	input := decisionSourceInput(t, s, otherEvent, "decision", "redirect")
	decisionSourceDeliver(t, s, d.RunID, input)
	for _, refs := range [][2]int64{{d.SourceDecision, 0}, {second.Seq, input}} {
		changed := d
		changed.SourceDecision, changed.SourceInput = refs[0], refs[1]
		if _, err := s.RecordDecision(ctx, changed, designAt()); err == nil {
			t.Fatal("원천 변경에 같은 call_id 허용", changed)
		}
	}
	for _, source := range []int64{0, second.Seq} {
		if _, err := s.RecordDecisionQuestion(ctx, d.RunID, "question", "어느 방향인가?", "판단 맥락", source, designAt()); err == nil {
			t.Fatal("질문 원천 변경에 같은 call_id 허용", source)
		}
	}
	if _, err := s.RecordDecisionQuestion(ctx, d.RunID, "question", "어느 방향인가?", "판단 맥락", 0, designAt()); err == nil {
		t.Fatal("기존 질문 writer로 연결 참조 삭제 허용")
	}
	stored, err := decisionSourceStored(t, s, q.RunID, q.Seq, "question")
	if err != nil || stored != q {
		t.Fatal("충돌 뒤 원 질문 변경", stored, err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM decisions WHERE call_id='response'`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM advisor_questions WHERE call_id='question'`, 1)
}

func checkDecisionSourceInputs(t *testing.T) {
	for _, outcome := range []string{"redirect", "error", "human", "answer"} {
		t.Run(outcome, func(t *testing.T) {
			s := newStore(t)
			ref := activeInputStore(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			run := startInputRun(t, s, ref)
			d := advisorSourceDecision(t, s, run, designAt())
			source, kind := d, "decision"
			if outcome == "human" || outcome == "answer" {
				source, kind = decisionSourceQuestion(t, s, run, "ask", d.Seq), "question"
			}
			input := decisionSourceInput(t, s, source, kind, outcome)
			decisionSourceDeliver(t, s, run, input)
			response := decisionSourceRecord(t, s, run, "response", d.Seq, input)
			if response.SourceDecision != d.Seq || response.SourceInput != input {
				t.Fatal("입력 신원 누락", response)
			}
		})
	}
}

func checkDecisionSourceScope(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	parent := startInputRun(t, s, ref)
	lane := advisorSourceLane(t, s, parent, designAt())
	parentD := advisorSourceDecision(t, s, parent, designAt())
	laneD := advisorSourceDecision(t, s, lane, designAt())
	input := decisionSourceInput(t, s, laneD, "decision", "redirect")
	decisionSourceDeliver(t, s, parent, input)
	decisionSourceRecord(t, s, parent, "from-lane", laneD.Seq, input)
	decisionSourceRecord(t, s, lane, "from-parent", parentD.Seq, 0)
	question := decisionSourceQuestion(t, s, parent, "lane-question", laneD.Seq)
	answer := decisionSourceInput(t, s, question, "question", "answer")
	decisionSourceDeliver(t, s, parent, answer)
	decisionSourceRecord(t, s, lane, "question-answer-from-parent", laneD.Seq, answer)
	if err := s.FinishRun(context.Background(), parent, "failed", graph.GateFailed, "", designAt()); err != nil {
		t.Fatal(err)
	}
	// This contract reads prior attempts independently of failure-choice execution.
	if _, err := s.db.Exec(`UPDATE tasks SET status='ready',attempt=attempt+1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	nextTask := moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	if nextTask.Attempt <= 1 {
		t.Fatal("이전 attempt fixture가 새 attempt를 만들지 않음", nextTask)
	}
	next := startInputRun(t, s, ref)
	response := decisionSourceRecord(t, s, next, "prior-attempt", laneD.Seq, answer)
	decisionSourceQuestion(t, s, next, "prior-question", parentD.Seq)
	if response.SourceDecision != laneD.Seq || response.SourceInput != answer || response.Attempt != nextTask.Attempt {
		t.Fatal("이전 attempt 참조", response)
	}
}

func checkDecisionSourceReject(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	d := advisorSourceDecision(t, s, run, designAt())
	otherRef := graph.TaskRef{GoalID: "G-1", ID: "T-2"}
	if _, err := s.db.Exec(`UPDATE tasks SET status='running',attempt=1 WHERE goal_id=? AND id=?`, otherRef.GoalID, otherRef.ID); err != nil {
		t.Fatal(err)
	}
	otherRun := startInputRun(t, s, otherRef)
	otherD := advisorSourceDecision(t, s, otherRun, designAt())
	q := decisionSourceQuestion(t, s, run, "plain-question", 0)
	for _, source := range []int64{-1, 999999, otherD.Seq} {
		before := decisionSourceState(t, s)
		candidate := Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: fmt.Sprint("bad-", source), Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: source}
		var refusal *DecisionInputError
		if _, err := s.RecordDecision(ctx, candidate, designAt()); !errors.As(err, &refusal) {
			t.Fatal("잘못된 D 응답 참조 거부 타입", source, err)
		}
		if _, err := s.RecordDecisionQuestion(ctx, run, candidate.CallID, "질문", "맥락", source, designAt()); !errors.As(err, &refusal) {
			t.Fatal("잘못된 D 질문 참조 거부 타입", source, err)
		}
		if after := decisionSourceState(t, s); before != after {
			t.Fatal("거부 뒤 도메인 변경", source, after)
		}
	}
	checkDecisionSourceInputReject(t, s, ref, run, d, otherD, q)
}

func checkDecisionSourceInputReject(t *testing.T, s *Store, ref graph.TaskRef, run int64, d, otherD, plainQ Event) {
	ctx := context.Background()
	undelivered := decisionSourceInput(t, s, d, "decision", "redirect")
	otherInput := decisionSourceInput(t, s, otherD, "decision", "redirect")
	decisionSourceDeliver(t, s, otherD.RunID, otherInput)
	plainAnswer := decisionSourceInput(t, s, plainQ, "question", "human")
	reviewerAnswer := decisionSourceInput(t, s, decisionSourceQuestion(t, s, run, "unlinked-reviewer", 0), "question", "answer")
	second := decisionSourceRecord(t, s, run, "second", 0, 0)
	secondEvent, err := decisionSourceStored(t, s, second.RunID, second.Seq, "decision")
	if err != nil {
		t.Fatal(err)
	}
	differentD := decisionSourceInput(t, s, secondEvent, "decision", "redirect")
	if err := s.Tell(ctx, ref, "일반 지시", "human"); err != nil {
		t.Fatal(err)
	}
	var tell int64
	if err := s.db.QueryRow(`SELECT id FROM task_inputs WHERE kind='tell' ORDER BY id DESC LIMIT 1`).Scan(&tell); err != nil {
		t.Fatal(err)
	}
	decisionSourceDeliver(t, s, run, plainAnswer, reviewerAnswer, differentD, tell)
	for _, row := range []struct {
		name          string
		source, input int64
	}{
		{"input without decision", 0, differentD},
		{"negative input", d.Seq, -1},
		{"missing input", d.Seq, 999999},
		{"undelivered input", d.Seq, undelivered},
		{"other task input", d.Seq, otherInput},
		{"unlinked human answer", d.Seq, plainAnswer},
		{"unlinked question reviewer answer", d.Seq, reviewerAnswer},
		{"different decision input", d.Seq, differentD},
		{"ordinary tell", d.Seq, tell},
	} {
		t.Run(row.name, func(t *testing.T) {
			before := decisionSourceState(t, s)
			candidate := Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: row.name, Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: row.source, SourceInput: row.input}
			var refusal *DecisionInputError
			if _, err := s.RecordDecision(ctx, candidate, designAt()); !errors.As(err, &refusal) {
				t.Fatal("잘못된 입력 참조 거부 타입", row, err)
			}
			if after := decisionSourceState(t, s); before != after {
				t.Fatal("입력 거부 뒤 도메인 변경", after)
			}
		})
	}
}

func checkDecisionSourceRollback(t *testing.T) {
	s := newStore(t)
	ref := activeInputStore(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := startInputRun(t, s, ref)
	d := advisorSourceDecision(t, s, run, designAt())
	ctx := context.Background()
	before := decisionSourceState(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_link AFTER INSERT ON decisions BEGIN SELECT RAISE(ABORT,'linked row failed'); END; CREATE TRIGGER reject_question AFTER INSERT ON advisor_questions BEGIN SELECT RAISE(ABORT,'linked row failed'); END`); err != nil {
		t.Fatal(err)
	}
	candidate := Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "response", Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: d.Seq}
	var refusal *DecisionInputError
	if _, err := s.RecordDecision(ctx, candidate, designAt()); err == nil || errors.As(err, &refusal) {
		t.Fatal("실패한 응답 저장을 입력 거부로 처리", err)
	}
	if _, err := s.RecordDecisionQuestion(ctx, run, "ask", "질문", "맥락", d.Seq, designAt()); err == nil || errors.As(err, &refusal) {
		t.Fatal("실패한 질문 저장을 입력 거부로 처리", err)
	}
	if after := decisionSourceState(t, s); before != after {
		t.Fatal("저장 실패 뒤 원천/응답 변경", after)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	if _, err := s.db.Exec(`DROP TRIGGER reject_link; DROP TRIGGER reject_question`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDecision(ctx, candidate, designAt()); err != nil {
		t.Fatal("실패 뒤 재처리", err)
	}
	if _, err := s.RecordDecisionQuestion(ctx, run, "ask", "질문", "맥락", d.Seq, designAt()); err != nil {
		t.Fatal("질문 실패 뒤 재처리", err)
	}
}

func checkDecisionSourceQuestionReject(t *testing.T) {
	for _, row := range []struct{ name, change string }{
		{"request kind", `UPDATE advisor_requests SET decision_id=(SELECT MIN(id) FROM decisions),question_id=NULL`},
		{"request parent", `UPDATE runs SET parent_run=(SELECT id FROM runs WHERE task_id='T-2' LIMIT 1) WHERE stage='advisor'`},
		{"input source run", `UPDATE task_inputs SET source_run=(SELECT id FROM runs WHERE task_id='T-2' LIMIT 1)`},
		{"input body", `UPDATE task_inputs SET body='wrong'`},
		{"input kind", `UPDATE task_inputs SET kind='redirect'`},
		{"different input D", `UPDATE task_inputs SET source_decision=(SELECT MAX(id) FROM decisions)`},
		{"failed child", `UPDATE runs SET status='failed',failure='provider_unavailable' WHERE stage='advisor'`},
		{"unconfirmed child", `UPDATE runs SET status='running',finished_at=NULL WHERE stage='advisor'`},
		{"undelivered answer", `UPDATE task_inputs SET delivered_run=NULL`},
		{"delivery owner", `UPDATE task_inputs SET delivered_run=(SELECT id FROM runs WHERE task_id='T-2' LIMIT 1)`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ref, run, d := decisionHistoryStart(t, s)
			q := decisionSourceQuestion(t, s, run, "question", d.Seq)
			input := decisionSourceInput(t, s, q, "question", "answer")
			decisionSourceDeliver(t, s, run, input)
			decisionViewRecord(t, s, decisionViewRun(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, 1, 0), "other")
			if _, err := s.db.Exec(row.change); err != nil {
				t.Fatal(err)
			}
			before := decisionSourceState(t, s)
			candidate := Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "response", Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: d.Seq, SourceInput: input}
			var refusal *DecisionInputError
			if _, err := s.RecordDecision(context.Background(), candidate, designAt()); !errors.As(err, &refusal) {
				t.Fatal("위조 질문 답 연결 의미 거부 누락", row.name, err)
			}
			if before != decisionSourceState(t, s) {
				t.Fatal("거부 뒤 부분 쓰기", row.name)
			}
		})
	}
}

func decisionSourceState(t *testing.T, s *Store) string {
	var inputs string
	err := s.db.QueryRow(`SELECT json_group_array(json_array(id,kind,body,source_turn,source_decision,source_question,source_run,delivered_run)) FROM task_inputs`).Scan(&inputs)
	if err != nil {
		t.Fatal(err)
	}
	var domains, questions string
	if err := s.db.QueryRow(`SELECT json_group_array(json_array(id,run_id,call_id,situation,choice,reason,paths,source_decision,source_input)) FROM decisions`).Scan(&domains); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT json_group_array(json_array(id,run_id,call_id,question,context,source_decision)) FROM advisor_questions`).Scan(&questions); err != nil {
		t.Fatal(err)
	}
	return goalUpdateSnapshot(t, s) + inputs + domains + questions
}

func checkDecisionSourceFailures(t *testing.T) {
	for _, failure := range []string{"SQL", "cancellation"} {
		t.Run(failure, func(t *testing.T) {
			s := newStore(t)
			ref, run, d := decisionHistoryStart(t, s)
			input := decisionSourceInput(t, s, decisionSourceQuestion(t, s, run, "source", d.Seq), "question", "answer")
			decisionSourceDeliver(t, s, run, input)
			candidate := Decision{RunID: run, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 1, CallID: "response", Situation: "상황", Choice: "선택", Reason: "이유", SourceDecision: d.Seq, SourceInput: input}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if failure == "SQL" {
				if _, err := s.db.Exec(`ALTER TABLE decisions RENAME COLUMN id TO broken_id`); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			var refusal *DecisionInputError
			if _, err := s.RecordDecision(ctx, candidate, designAt()); err == nil || errors.As(err, &refusal) {
				t.Fatal("실제 장애를 입력 거부로 처리", err)
			}
			if _, err := s.RecordDecisionQuestion(ctx, run, "ask", "질문", "맥락", d.Seq, designAt()); err == nil || errors.As(err, &refusal) {
				t.Fatal("실제 질문 장애를 입력 거부로 처리", err)
			}
		})
	}
}

func decisionSourceStored(t *testing.T, s *Store, run, id int64, kind string) (Event, error) {
	t.Helper()
	sources, err := s.AdvisorSources(context.Background(), run)
	if err != nil {
		return Event{}, err
	}
	for _, source := range sources {
		if source.Seq == id && source.Kind == kind && source.RunID == run {
			return source, nil
		}
	}
	return Event{}, fmt.Errorf("missing %s %d", kind, id)
}
