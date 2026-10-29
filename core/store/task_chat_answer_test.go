package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

type taskAnswerFixture struct {
	ref                       graph.TaskRef
	chat, turn, run, question int64
}

func newTaskAnswer(t *testing.T, s *Store) taskAnswerFixture {
	ref, _, question := humanQuestionTask(t, s)
	humanQuestionActive(t, s)
	ctx, at := context.Background(), designAt()
	chat, _, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	d, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "確定した回答", AcceptsChoices: true}, at)
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	_, err = s.ClaimDesignQueue(ctx, chat, d.ID, d.EditVersion, run, at)
	designError(t, err, nil)
	return taskAnswerFixture{ref, chat, d.ID, run, question}
}

func TestTaskQuestionAnswer(t *testing.T) {
	t.Run("atomic acceptance and durable repeated input", checkTaskAnswerAccept)
	t.Run("decision answer is human input", checkTaskAnswerDecision)
	t.Run("failed source and queue writes roll back", checkTaskAnswerFailure)
	t.Run("different answers serialize", checkTaskAnswerRace)
	t.Run("open publishes a usable input trigger", checkTaskAnswerSchema)
	for _, state := range []string{"user_stop", "answer_wait", "deselected", "interrupted question"} {
		t.Run(state, func(t *testing.T) { checkTaskAnswerState(t, state) })
	}
	for _, state := range []string{"other room", "other task", "general room", "automatic", "question display", "forward", "cancelled", "steered", "pending steer", "stopped", "closed run", "wrong run", "done", "closed", "retired", "inactive", "answered by tell", "blank"} {
		t.Run(state, func(t *testing.T) { checkTaskAnswerReject(t, state) })
	}
}

func checkTaskAnswerSchema(t *testing.T) {
	path := taskQuestionOldDB(t)
	old, err := openChanges(writerDSN(path), path)
	designError(t, err, nil)
	defer old.Close()
	ref, _, question := humanQuestionTask(t, old)
	humanQuestionActive(t, old)
	installer, err := openChanges(writerDSN(path), path)
	designError(t, err, nil)
	defer installer.Close()
	// Exercise the old writer after the schema commit, before later Open initialization.
	designError(t, applyOpenSchema(installer.db), nil)
	designError(t, old.Tell(context.Background(), ref, "old writer answer", "human"), nil)
	inputCount(t, old.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE kind='human_answer' AND source_question=%d AND body='old writer answer'`, question), 1)
}

func checkTaskAnswerAccept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answers.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	// Answer an explicit later seq, never the minimum question guessed by tell.
	var parent int64
	designError(t, s.db.QueryRow(`SELECT parent_run FROM runs WHERE id=(SELECT run_id FROM events WHERE seq=?)`, f.question).Scan(&parent), nil)
	later := taskWaitQuestion(t, s, parent, at)
	before, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	id, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, later, "選択 B\n確認済み", at)
	designError(t, err, nil)
	if id <= 0 {
		t.Fatal("answer has no input id")
	}
	checkTaskAnswerSource(t, s, f, later, id, "選択 B\n確認済み")
	questions, err := s.HumanQuestions(ctx, f.ref)
	designError(t, err, nil)
	if len(questions) != 1 || questions[0].Seq != f.question {
		t.Fatal("explicit answer resolved the wrong question", questions)
	}
	after, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("answer changed task execution", before, after)
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	designError(t, s.FinishRun(ctx, f.run, "interrupted", graph.Interrupted, "{}", Usage{}, at), nil)
	restarted, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	inputs, err := s.DesignDeliveries(ctx, f.chat)
	designError(t, err, nil)
	for _, input := range inputs {
		if input.ID == f.turn {
			_, err = s.ClaimDesignQueue(ctx, f.chat, f.turn, input.EditVersion, restarted, at)
			designError(t, err, nil)
		}
	}
	again, err := s.AnswerTaskChat(ctx, f.chat, f.turn, restarted, later, "選択 B\n確認済み", at)
	designError(t, err, nil)
	if again != id {
		t.Fatalf("reopened answer changed id: %d != %d", again, id)
	}
	if _, err = s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, later, "different", at); err == nil {
		t.Fatal("same turn changed an accepted answer")
	}
	_, err = s.db.Exec(`UPDATE design_turns SET answer='done',delivery='done' WHERE id=?`, f.turn)
	designError(t, err, nil)
	designError(t, s.FinishRun(ctx, restarted, "succeeded", "", "", Usage{}, at), nil)
	again, err = s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, later, "選択 B\n確認済み", at)
	designError(t, err, nil)
	if again != id {
		t.Fatal("completed acceptance lost its input id", again, id)
	}
	d, err := s.AcceptDesignTurn(ctx, f.chat, DesignTurnInput{Text: "new answer"}, at)
	designError(t, err, nil)
	if _, err = s.AnswerTaskChat(ctx, f.chat, d.ID, f.run, later, "選択 B\n確認済み", at); err == nil {
		t.Fatal("later human turn replaced an accepted answer")
	}
	checkTaskAnswerSource(t, s, f, later, id, "選択 B\n確認済み")
}

func checkTaskAnswerSource(t *testing.T, s *Store, f taskAnswerFixture, question, id int64, text string) {
	var body, payload string
	var source int64
	err := s.db.QueryRow(`SELECT i.body,e.payload,i.source_run FROM task_inputs i JOIN events e ON e.seq=i.source_event
	 WHERE i.id=? AND i.kind='human_answer' AND i.source_question=? AND i.goal_id=? AND i.task_id=?`, id, question, f.ref.GoalID, f.ref.ID).Scan(&body, &payload, &source)
	designError(t, err, nil)
	var decoded map[string]map[string]any
	designError(t, json.Unmarshal([]byte(payload), &decoded), nil)
	a := decoded["task_chat_answer"]
	if body != text || source != f.run || a["chat"] != float64(f.chat) || a["turn"] != float64(f.turn) || a["run"] != float64(f.run) || a["question"] != float64(question) || a["text"] != text {
		t.Fatal("answer lost canonical source", body, payload, source)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d`, question), 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.task_chat_answer')='object'`, 1)
}

func checkTaskAnswerDecision(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, f.turn, f.run, "choose", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, f.run, "succeeded", "", "", Usage{}, at), nil)
	d, err := s.AnswerDesignChoice(ctx, f.chat, f.turn, []DesignAnswer{{OptionID: "a"}, {Text: "決めた"}}, DesignTurnInput{RequestID: "human-choice"}, at)
	designError(t, err, nil)
	f.turn = d.ID
	f.run, err = s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	_, err = s.ClaimDesignQueue(ctx, f.chat, d.ID, d.EditVersion, f.run, at)
	designError(t, err, nil)
	id, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, "決定", at)
	designError(t, err, nil)
	checkTaskAnswerSource(t, s, f, f.question, id, "決定")
}

func checkTaskAnswerFailure(t *testing.T) {
	s, path := newExecutionStore(t)
	f := newTaskAnswer(t, s)
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, target := range []string{"events", "task_inputs"} {
		_, err = s.db.Exec(`CREATE TRIGGER reject_chat_answer BEFORE INSERT ON ` + target + ` BEGIN SELECT RAISE(ABORT,'answer failure'); END`)
		designError(t, err, nil)
		if _, err = s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, "answer", designAt()); err == nil {
			t.Fatal("failed write accepted", target)
		}
		if before != goalUpdateSnapshot(t, s) || before != goalUpdateSnapshot(t, reader) {
			t.Fatal("failed answer left partial state", target)
		}
		questions, err := reader.HumanQuestions(ctx, f.ref)
		designError(t, err, nil)
		if len(questions) != 1 || questions[0].Seq != f.question {
			t.Fatal("failed answer resolved question", questions)
		}
		_, err = s.db.Exec(`DROP TRIGGER reject_chat_answer`)
		designError(t, err, nil)
	}
}

func checkTaskAnswerRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "race.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	f := newTaskAnswer(t, a)
	b, err := Open(path)
	designError(t, err, nil)
	defer b.Close()
	deadline, _ := t.Deadline()
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	type result struct {
		id   int64
		text string
		err  error
	}
	start, results := make(chan struct{}), make(chan result, 2)
	for i, s := range []*Store{a, b} {
		go func(s *Store, text string) {
			<-start
			id, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, text, designAt())
			results <- result{id, text, err}
		}(s, fmt.Sprint(i))
	}
	close(start)
	first, second := <-results, <-results
	if (first.err == nil) == (second.err == nil) {
		t.Fatalf("want one accepted answer, got %+v %+v", first, second)
	}
	if first.err != nil {
		first = second
	}
	checkTaskAnswerSource(t, a, f, f.question, first.id, first.text)
}

func checkTaskAnswerReject(t *testing.T, state string) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	text := "answer"
	query := map[string]string{
		"other task":       `UPDATE design_chats SET task_id='b'`,
		"general room":     `UPDATE design_chats SET task_goal_id='',task_id=''`,
		"automatic":        `UPDATE design_turns SET kind='revise' WHERE id=?`,
		"question display": `UPDATE design_turns SET kind='task_question' WHERE id=?`,
		"forward":          `UPDATE design_turns SET request_id='forward:1:2' WHERE id=?`,
		"cancelled":        `UPDATE design_turns SET delivery='cancelled' WHERE id=?`,
		"steered":          `UPDATE design_turns SET delivery='steered' WHERE id=?`,
		"closed run":       `UPDATE runs SET status='interrupted' WHERE id=?`,
		"done":             `UPDATE tasks SET status='done' WHERE goal_id='g' AND id='a'`,
		"closed":           `UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id='g' AND id='a'`,
		"retired":          `UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'`,
		"inactive":         `UPDATE run_control SET task_inputs_active=0`,
	}[state]
	if query != "" {
		arg := f.turn
		if state == "closed run" {
			arg = f.run
		}
		_, err := s.db.Exec(query, arg)
		designError(t, err, nil)
	}
	switch state {
	case "other room":
		f.chat, _ = newDesignChat(t, s, "other", at)
	case "wrong run":
		f.run++
	case "pending steer":
		_, err := s.AcceptDesignTurn(ctx, f.chat, DesignTurnInput{Text: "new direction", Mode: "steer", RequestID: "steer-answer"}, at)
		designError(t, err, nil)
	case "stopped":
		designError(t, s.StopDesignTurn(ctx, f.chat, f.turn, at), nil)
	case "answered by tell":
		designError(t, s.Tell(ctx, f.ref, "already accepted", "human"), nil)
	case "blank":
		text = " \n"
	}
	before := goalUpdateSnapshot(t, s)
	if _, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, text, at); err == nil {
		t.Fatal("invalid answer accepted", state)
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("rejected answer changed durable state", state)
	}
}

func checkTaskAnswerState(t *testing.T, state string) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	query := map[string]string{
		"user_stop":            `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`,
		"answer_wait":          `UPDATE tasks SET status='paused',pause_reason='answer_wait',execution_selected=1 WHERE goal_id='g' AND id='a'`,
		"deselected":           `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`,
		"interrupted question": `UPDATE runs SET status='interrupted' WHERE goal_id='g' AND task_id='a' AND stage='implement'`,
	}[state]
	_, err := s.db.Exec(query)
	designError(t, err, nil)
	ctx := context.Background()
	before, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	id, err := s.AnswerTaskChat(ctx, f.chat, f.turn, f.run, f.question, "human answer", designAt())
	designError(t, err, nil)
	checkTaskAnswerSource(t, s, f, f.question, id, "human answer")
	after, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("answer changed execution policy", before, after)
	}
}
