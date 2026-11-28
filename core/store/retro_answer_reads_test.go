package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetroAnswerReads(t *testing.T) {
	t.Run("zero when empty", checkRetroAnswerReadsEmpty)
	t.Run("delivered boundaries", checkRetroAnswerDelivered)
	t.Run("read ownership and markers", checkRetroAnswerRead)
	t.Run("cited unread timing and ownership", checkRetroAnswerCitedUnread)
	t.Run("query plans use indexes", checkRetroAnswerReadPlans)
}

func checkRetroAnswerReadsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retro-answers.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1})
	insertAnswerInputRow(t, s, "G-1", "T-1", "tell", 0, parent, retroAt(10))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 0, parent, retroAt(20))

	checkZero := func(db *Store) {
		var before, after int64
		if err := db.db.QueryRow(`SELECT total_changes()`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		m := retroRead(t, db)
		if err := db.db.QueryRow(`SELECT total_changes()`).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Fatalf("read changed store: %d -> %d", before, after)
		}
		for _, key := range []string{"human_answers.delivered", "human_answers.read", "human_answers.cited_unread"} {
			retroValue(t, m, key, 0)
			retroIDs(t, m, key)
		}
	}
	checkZero(s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	checkZero(ro)
}

func checkRetroAnswerDelivered(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
	rStart := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1})
	rMid := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 2})
	rEnd := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 3})
	rOther := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 4})

	// Counted: chat human answers delivered inside [0, 600).
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 10, rStart, retroAt(0))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 11, rMid, retroAt(100))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 12, rEnd, retroAt(599))

	// Excluded: tell, human_answer without source_turn, undelivered, outside window.
	insertAnswerInputRow(t, s, "G-1", "T-1", "tell", 0, rOther, retroAt(10))
	insertAnswerInputRow(t, s, "G-1", "T-1", "tell", 13, rOther, retroAt(11))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 0, rOther, retroAt(12))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 14, 0, retroAt(13))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 15, rOther, retroAt(-1))
	insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 16, rOther, retroAt(600))

	m := retroRead(t, s)
	retroValue(t, m, "human_answers.delivered", 3)
	retroIDs(t, m, "human_answers.delivered", rStart, rMid, rEnd)
	retroValue(t, m, "human_answers.read", 0)
	retroIDs(t, m, "human_answers.read")

	shifted, err := s.RetroMetrics(context.Background(), retroAt(0).Add(time.Nanosecond), retroAt(600).Add(time.Nanosecond), nil)
	if err != nil {
		t.Fatal(err)
	}
	retroValue(t, shifted, "human_answers.delivered", 3)
	retroIDs(t, shifted, "human_answers.delivered", rMid, rEnd, rOther)
}

func checkRetroAnswerRead(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
	retroTaskRow(t, s, "G-1", "T-2", "running", 2, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1})
	lane := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: 1, ParentRun: parent})
	advisor := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "advisor", Attempt: 1, Round: 1, ParentRun: parent})
	otherParent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-2", Stage: "implement", Attempt: 1, Round: 1})
	otherLane := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: 1, ParentRun: otherParent})
	otherAdvisor := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "advisor", Attempt: 1, Round: 1, ParentRun: otherParent})

	inParent := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 20, parent, retroAt(10))
	inLane := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 21, parent, retroAt(11))
	inAdvisor := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 22, parent, retroAt(12))
	inOtherTask := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 23, parent, retroAt(13))
	inWrongID := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 24, parent, retroAt(14))
	inCallOnly := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 25, parent, retroAt(15))
	inErrors := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 26, parent, retroAt(16))
	inBadMarker := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 27, parent, retroAt(17))
	inUndelivered := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 28, 0, retroAt(18))
	inBeforePeriod := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 29, parent, retroAt(-5))

	// Valid reads on owning Task lineage (parent, lane, advisor).
	// Repeated read of inParent by lane must still count inParent once while keeping both runs.
	insertGoalChatReadEvent(t, s, parent, inParent, retroAt(20))
	insertGoalChatReadEvent(t, s, lane, inParent, retroAt(21))
	insertGoalChatReadEvent(t, s, lane, inLane, retroAt(22))
	insertGoalChatReadEvent(t, s, advisor, inAdvisor, retroAt(23))

	// Other Task lineage (parent, lane, advisor) reading inOtherTask must not count.
	insertGoalChatReadEvent(t, s, otherParent, inOtherTask, retroAt(24))
	insertGoalChatReadEvent(t, s, otherLane, inOtherTask, retroAt(25))
	insertGoalChatReadEvent(t, s, otherAdvisor, inOtherTask, retroAt(26))

	// Different input number on same Task must not count for inWrongID.
	insertGoalChatReadEvent(t, s, parent, inWrongID+999, retroAt(27))

	// tool_call without tool_result must not count.
	insertRawEvent(t, s, parent, "tool_call", fmt.Sprintf(`{"type":"function_call","call_id":"c1","name":"read_goal_chat","arguments":"{\"input\":%d}"}`, inCallOnly), retroAt(28))
	insertRawEvent(t, s, parent, "tool_call", fmt.Sprintf(`{"type":"function_call","call_id":"c2","name":"read_goal_chat","goal_chat_read":{"input":%d}}`, inCallOnly), retroAt(29))

	// Failed tool_result payloads without goal_chat_read marker must not count.
	insertRawEvent(t, s, parent, "tool_result", `{"type":"function_call_output","call_id":"e1","output":"tool_error: input must be a positive integer"}`, retroAt(30))
	insertRawEvent(t, s, parent, "tool_result", fmt.Sprintf(`{"type":"function_call_output","call_id":"e2","output":"tool_error: task input %d has no Goal chat answer source"}`, inErrors), retroAt(31))

	// Malformed or non-object goal_chat_read markers must not count.
	insertRawEvent(t, s, parent, "tool_result", `{"type":"function_call_output","call_id":"b1","goal_chat_read":null}`, retroAt(32))
	insertRawEvent(t, s, parent, "tool_result", fmt.Sprintf(`{"type":"function_call_output","call_id":"b2","goal_chat_read":%d}`, inBadMarker), retroAt(33))
	insertRawEvent(t, s, parent, "tool_result", fmt.Sprintf(`{"type":"function_call_output","call_id":"b3","goal_chat_read":{"input":"%d"}}`, inBadMarker), retroAt(34))
	insertRawEvent(t, s, parent, "tool_result", `not-json`, retroAt(35))

	// Read of undelivered or out-of-period input must not count in delivered or read.
	insertGoalChatReadEvent(t, s, parent, inUndelivered, retroAt(36))
	insertGoalChatReadEvent(t, s, parent, inBeforePeriod, retroAt(37))

	m := retroRead(t, s)
	retroValue(t, m, "human_answers.delivered", 8)
	retroIDs(t, m, "human_answers.delivered", parent)
	retroValue(t, m, "human_answers.read", 3)
	retroIDs(t, m, "human_answers.read", parent, lane, advisor)
}

func checkRetroAnswerCitedUnread(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
	retroTaskRow(t, s, "G-1", "T-2", "running", 2, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1})
	parentLate := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 2})
	parentFailed := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 3})
	parentNever := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 4})
	parentUndelivered := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 5})
	lane := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: 1, ParentRun: parent})
	advisor := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "advisor", Attempt: 1, Round: 1, ParentRun: parent})
	otherParent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-2", Stage: "implement", Attempt: 1, Round: 1})
	otherLane := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: 1, ParentRun: otherParent})

	inReadAfter := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 30, parentLate, retroAt(10))
	inFailedOnly := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 31, parentFailed, retroAt(10))
	inNeverRead := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 32, parentNever, retroAt(10))
	inLaneUnread := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 33, parent, retroAt(10))
	inUndelivered := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 34, 0, retroAt(-30))
	inReadByLane := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 35, parent, retroAt(10))
	inReadByAdvisor := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 36, parent, retroAt(10))
	inReadSameTime := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 37, parent, retroAt(10))
	inDirectAnswer := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 0, parent, retroAt(10))

	// Read only after decision -> cited_unread.
	insertDecisionRow(t, s, parentLate, "G-1", "T-1", "d-after", inReadAfter, retroAt(50))
	insertGoalChatReadEvent(t, s, parentLate, inReadAfter, retroAt(51))

	// Failed call only -> cited_unread.
	insertRawEvent(t, s, parentFailed, "tool_call", fmt.Sprintf(`{"type":"function_call","call_id":"fc1","name":"read_goal_chat","arguments":"{\"input\":%d}"}`, inFailedOnly), retroAt(40))
	insertRawEvent(t, s, parentFailed, "tool_result", `{"type":"function_call_output","call_id":"fc1","output":"tool_error: callback failed"}`, retroAt(41))
	insertDecisionRow(t, s, parentFailed, "G-1", "T-1", "d-failed", inFailedOnly, retroAt(50))

	// Never read (only another Task lineage read it) -> cited_unread.
	insertGoalChatReadEvent(t, s, otherLane, inNeverRead, retroAt(20))
	insertDecisionRow(t, s, parentNever, "G-1", "T-1", "d-never", inNeverRead, retroAt(50))

	// Lane decision citing an unread input -> cited_unread (runs includes lane).
	insertDecisionRow(t, s, lane, "G-1", "T-1", "d-lane-unread", inLaneUnread, retroAt(50))

	// Undelivered chat answer created before period, cited inside period without read -> cited_unread.
	insertDecisionRow(t, s, parentUndelivered, "G-1", "T-1", "d-undelivered", inUndelivered, retroAt(50))

	// Read before decision by lane child (including reads before period) -> NOT cited_unread.
	insertGoalChatReadEvent(t, s, lane, inReadByLane, retroAt(-10))
	insertGoalChatReadEvent(t, s, lane, inReadByLane, retroAt(60))
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-lane-read", inReadByLane, retroAt(50))

	// Read before decision by advisor child -> NOT cited_unread.
	insertGoalChatReadEvent(t, s, advisor, inReadByAdvisor, retroAt(45))
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-advisor-read", inReadByAdvisor, retroAt(50))

	// Read at exact decision timestamp (<= decision time) -> NOT cited_unread.
	insertGoalChatReadEvent(t, s, parent, inReadSameTime, retroAt(50))
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-same-time", inReadSameTime, retroAt(50))

	// Non-chat human_answer (source_turn NULL) -> NOT cited_unread.
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-direct", inDirectAnswer, retroAt(50))

	// Out-of-period decisions -> NOT cited_unread.
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-before", inNeverRead, retroAt(-1))
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-until", inNeverRead, retroAt(600))

	m := retroRead(t, s)
	retroValue(t, m, "human_answers.cited_unread", 5)
	retroIDs(t, m, "human_answers.cited_unread", parentLate, parentFailed, parentNever, parentUndelivered, lane)
}

func checkRetroAnswerReadPlans(t *testing.T) {
	s := newStore(t)
	retroTaskRow(t, s, "G-1", "T-1", "running", 1, `[]`)
	retroTaskRow(t, s, "G-1", "T-2", "running", 2, `[]`)
	parent := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1})
	lane := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: 1, ParentRun: parent})
	in := insertAnswerInputRow(t, s, "G-1", "T-1", "human_answer", 40, parent, retroAt(10))
	insertGoalChatReadEvent(t, s, lane, in, retroAt(20))
	insertDecisionRow(t, s, parent, "G-1", "T-1", "d-plan", in, retroAt(30))

	for i := range 40 {
		noise := retroRunRow(t, s, Run{GoalID: "G-1", TaskID: "T-2", Stage: "implement", Attempt: 1, Round: i + 1})
		noiseChild := retroRunRow(t, s, Run{GoalID: LanesGoal, TaskID: LanesTask, Stage: "implement", Attempt: 1, Round: i + 1, ParentRun: noise})
		insertRawEvent(t, s, noiseChild, "tool_result", `{"type":"function_call_output","output":"noise"}`, retroAt(10))
	}

	checkPlans := func(phase string) {
		for _, q := range []struct {
			name, sql string
		}{
			{"read", readAnswersSQL()},
			{"cited_unread", citedUnreadAnswersSQL()},
		} {
			t.Run(phase+"/"+q.name, func(t *testing.T) {
				_, plan := readQueryPlan(t, s.db, q.sql)
				checkHumanQuestionPlanText(t, plan)
				if !strings.Contains(plan, "events_run_kind (run_id=? AND kind=?)") {
					t.Errorf("events_run_kind index missing:\n%s", plan)
				}
			})
		}
	}
	checkPlans("before_analyze")
	if _, err := s.db.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	checkPlans("after_analyze")
}

func insertAnswerInputRow(t *testing.T, s *Store, goal, task, kind string, sourceTurn, deliveredRun int64, at time.Time) int64 {
	t.Helper()
	var turn, delivered any
	if sourceTurn > 0 {
		turn = sourceTurn
	}
	if deliveredRun > 0 {
		delivered = deliveredRun
	}
	res, err := s.db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_turn,delivered_run) VALUES(?,?,?,?,?,?,?)`,
		goal, task, kind, "body", timestamp(at), turn, delivered)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func insertGoalChatReadEvent(t *testing.T, s *Store, runID, inputID int64, at time.Time) {
	t.Helper()
	payload := fmt.Sprintf(`{"type":"function_call_output","call_id":"read-%d-%d","output":"ok","goal_chat_read":{"input":%d}}`, runID, inputID, inputID)
	insertRawEvent(t, s, runID, "tool_result", payload, at)
}

func insertRawEvent(t *testing.T, s *Store, runID int64, kind, payload string, at time.Time) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,?,?)`, runID, timestamp(at), kind, payload); err != nil {
		t.Fatal(err)
	}
}

func insertDecisionRow(t *testing.T, s *Store, runID int64, goal, task, callID string, sourceInput int64, at time.Time) {
	t.Helper()
	var input any
	if sourceInput > 0 {
		input = sourceInput
	}
	if _, err := s.db.Exec(`INSERT INTO decisions(run_id,goal_id,task_id,call_id,situation,choice,reason,paths,source_input,at) VALUES(?,?,?,?,?,?,?,'[]',?,?)`,
		runID, goal, task, callID, "situation", "choice", "reason", input, timestamp(at)); err != nil {
		t.Fatal(err)
	}
}
