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
	ctx, at := context.Background(), designAt()
	chat, _, err := s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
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
	t.Run("answers and turn completion commit together", checkTaskAnswerAccept)
	t.Run("second answer rejection rolls back completion", checkTaskAnswerBatch)
	t.Run("answers cannot leave a card or follow-up", checkTaskAnswerCombination)
	t.Run("malformed answers rejected without writes", checkTaskAnswerInvalid)
	t.Run("decision answer is human input", checkTaskAnswerDecision)
	t.Run("failed source and queue writes roll back", checkTaskAnswerFailure)
	t.Run("different answers serialize", checkTaskAnswerRace)
	for _, state := range []string{"user_stop", "answer_wait", "deselected", "interrupted question"} {
		t.Run(state, func(t *testing.T) { checkTaskAnswerState(t, state) })
	}
	for _, state := range []string{"other goal", "general room", "automatic", "review", "question display", "forward", "cancelled", "steered", "pending steer", "stopped", "closed run", "wrong run", "done", "closed", "retired", "answered by tell"} {
		t.Run(state, func(t *testing.T) { checkTaskAnswerReject(t, state) })
	}
}

func completeTaskAnswer(t *testing.T, s *Store, turn, run, question int64, text string) int64 {
	t.Helper()
	designError(t, s.AnswerDesignTurn(context.Background(), turn, run, "접수", DesignTurnMeta{TaskAnswers: []TaskAnswer{{Question: question, Text: text}}}, designAt()), nil)
	var id int64
	designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE source_turn=? AND source_question=?`, turn, question).Scan(&id), nil)
	return id
}

func checkTaskAnswerAccept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answers.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer func() { s.Close() }()
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	other := graph.TaskRef{GoalID: f.ref.GoalID, ID: "T-2"}
	later := goalRoomQuestion(t, s, other)
	chat, display, err := s.seedTaskQuestion(ctx, other, later, "", "sandbox", "second task", at)
	designError(t, err, nil)
	if chat != f.chat {
		t.Fatal("second question did not join the first room", chat, f.chat)
	}
	answers := []TaskAnswer{{Question: later, Text: "選択 B\n確認済み"}, {Question: f.question, Text: "first question answer"}}
	before, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	designError(t, s.CheckTaskAnswers(ctx, f.turn, f.run, answers), nil)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	turn, err := s.DesignTurn(ctx, f.turn)
	designError(t, err, nil)
	if turn.Complete() {
		t.Fatal("read check completed turn", turn)
	}
	designError(t, s.AnswerDesignTurnThen(ctx, f.turn, f.run, "accepted", DesignTurnMeta{TaskAnswers: answers}, at, nil), nil)
	for _, answer := range answers {
		var id int64
		designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE source_question=?`, answer.Question).Scan(&id), nil)
		owner := f
		if answer.Question == later {
			owner.ref = other
		}
		checkTaskAnswerSource(t, s, owner, answer.Question, id, answer.Text)
	}
	posted, err := s.DesignTurn(ctx, display)
	designError(t, err, nil)
	if posted.TaskAnswerInput == 0 || !reflect.DeepEqual(posted.TaskQuestionTask, other) {
		t.Fatal("second Task answer did not appear on its display", posted)
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 2)
	turn, err = s.DesignTurn(ctx, f.turn)
	designError(t, err, nil)
	if turn.Answer != "accepted" || turn.AnsweredAt.IsZero() {
		t.Fatal("answer committed without completed reply", turn)
	}
	questions, err := s.HumanQuestions(ctx, f.ref)
	designError(t, err, nil)
	if len(questions) != 0 {
		t.Fatal("accepted answers did not resolve questions", questions)
	}
	after, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("answer changed task execution", before, after)
	}
	if err := s.AnswerDesignTurn(ctx, f.turn, f.run, "accepted", DesignTurnMeta{TaskAnswers: answers}, at); err == nil {
		t.Fatal("completed turn accepted answers again")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 2)
}

func goalRoomQuestion(t *testing.T, s *Store, ref graph.TaskRef) int64 {
	t.Helper()
	_, err := s.db.Exec(`UPDATE tasks SET status='running',attempt=1 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	at := designAt()
	parent := humanQuestionRun(t, s, ref, "implement", 1, at)
	return taskWaitQuestion(t, s, parent, at)
}

func checkTaskAnswerBatch(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	answers := []TaskAnswer{{Question: f.question, Text: "first"}, {Question: f.question + 1, Text: "not open"}}
	before := decisionViewSourceState(t, s, f.chat)
	if err := s.AnswerDesignTurn(context.Background(), f.turn, f.run, "reply", DesignTurnMeta{TaskAnswers: answers}, designAt()); err == nil {
		t.Fatal("accepted nonexistent second question")
	}
	if !reflect.DeepEqual(before, decisionViewSourceState(t, s, f.chat)) {
		t.Fatal("rejected batch changed inputs or turn")
	}
}

func checkTaskAnswerCombination(t *testing.T) {
	for _, kind := range []string{"decision", "review", "revise"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			f := newTaskAnswer(t, s)
			meta := DesignTurnMeta{TaskAnswers: []TaskAnswer{{Question: f.question, Text: "answer"}}}
			var next *DesignTurnNext
			if kind == "decision" {
				meta.Decision = json.RawMessage(choiceCard)
			} else {
				next = &DesignTurnNext{Kind: kind, Text: "follow-up"}
			}
			before := decisionViewSourceState(t, s, f.chat)
			if err := s.AnswerDesignTurnThen(context.Background(), f.turn, f.run, "reply", meta, designAt(), next); err == nil {
				t.Fatal("accepted answers with card or follow-up")
			}
			if !reflect.DeepEqual(before, decisionViewSourceState(t, s, f.chat)) {
				t.Fatal("rejected combination changed inputs or turn")
			}
		})
	}
}

func checkTaskAnswerSource(t *testing.T, s *Store, f taskAnswerFixture, question, id int64, text string) {
	var body string
	var source, turn, chat int64
	err := s.db.QueryRow(`SELECT i.body,i.source_run,i.source_turn,t.chat_id FROM task_inputs i JOIN design_turns t ON t.id=i.source_turn WHERE i.id=? AND i.kind='human_answer' AND i.source_question=? AND i.goal_id=? AND i.task_id=?`, id, question, f.ref.GoalID, f.ref.ID).Scan(&body, &source, &turn, &chat)
	designError(t, err, nil)
	if body != text || source != f.run || turn != f.turn || chat != f.chat {
		t.Fatal("answer lost canonical source", body, source, turn, chat)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d`, question), 1)
}

func checkTaskAnswerDecision(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, f.turn, f.run, "choose", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, f.run, "succeeded", "", "", at), nil)
	d, err := s.AnswerDesignChoice(ctx, f.chat, f.turn, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "human-choice"}, at)
	designError(t, err, nil)
	f.turn = d.ID
	f.run, err = s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	_, err = s.ClaimDesignQueue(ctx, f.chat, d.ID, d.EditVersion, f.run, at)
	designError(t, err, nil)
	id := completeTaskAnswer(t, s, f.turn, f.run, f.question, "決定")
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
	for _, target := range []string{"INSERT ON task_inputs", "UPDATE ON design_turns"} {
		_, err = s.db.Exec(`CREATE TRIGGER reject_chat_answer BEFORE ` + target + ` BEGIN SELECT RAISE(ABORT,'answer failure'); END`)
		designError(t, err, nil)
		if err = s.AnswerDesignTurn(ctx, f.turn, f.run, "reply", DesignTurnMeta{TaskAnswers: []TaskAnswer{{Question: f.question, Text: "answer"}}}, designAt()); err == nil {
			t.Fatal("failed write accepted", target)
		}
		if before != goalUpdateSnapshot(t, s) || before != goalUpdateSnapshot(t, reader) {
			t.Fatal("failed answer left partial state", target)
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
		turn, readErr := reader.DesignTurn(ctx, f.turn)
		designError(t, readErr, nil)
		if turn.Complete() {
			t.Fatal("failed write completed turn", turn)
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
	ctx := contractContext(t)
	type result struct {
		id   int64
		text string
		err  error
	}
	start, results := make(chan struct{}), make(chan result, 2)
	for i, s := range []*Store{a, b} {
		go func(s *Store, text string) {
			<-start
			err := s.AnswerDesignTurn(ctx, f.turn, f.run, "reply", DesignTurnMeta{TaskAnswers: []TaskAnswer{{Question: f.question, Text: text}}}, designAt())
			results <- result{text: text, err: err}
		}(s, fmt.Sprint(i))
	}
	close(start)
	first, second := <-results, <-results
	if ctx.Err() != nil {
		t.Fatal("test deadline while waiting for serialized answers", ctx.Err())
	}
	if (first.err == nil) == (second.err == nil) {
		t.Fatalf("want one accepted answer, got %+v %+v", first, second)
	}
	if first.err != nil {
		first = second
	}
	designError(t, a.db.QueryRow(`SELECT id FROM task_inputs WHERE source_question=?`, f.question).Scan(&first.id), nil)
	checkTaskAnswerSource(t, a, f, f.question, first.id, first.text)
}

func setInvalidTaskAnswer(t *testing.T, s *Store, f taskAnswerFixture, state string) taskAnswerFixture {
	t.Helper()
	ctx, at := t.Context(), designAt()
	query := map[string]string{
		"general room":     `UPDATE design_chats SET goal_id=NULL WHERE id=(SELECT chat_id FROM design_turns WHERE id=?)`,
		"automatic":        `UPDATE design_turns SET kind='revise' WHERE id=?`,
		"review":           `UPDATE design_turns SET kind='review' WHERE id=?`,
		"question display": `UPDATE design_turns SET kind='task_question' WHERE id=?`,
		"forward":          `UPDATE design_turns SET request_id='forward:1:2' WHERE id=?`,
		"cancelled":        `UPDATE design_turns SET delivery='cancelled' WHERE id=?`,
		"steered":          `UPDATE design_turns SET delivery='steered' WHERE id=?`,
		"closed run":       `UPDATE runs SET status='interrupted' WHERE id=?`,
		"done":             `UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-1'`,
		"closed":           `UPDATE tasks SET status='blocked',blocked_reason='closed: end' WHERE goal_id='G-1' AND id='T-1'`,
		"retired":          `UPDATE tasks SET attempt=2 WHERE goal_id='G-1' AND id='T-1'`,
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
	case "other goal":
		addGoalText(t, s, seqGoal("other", "a"))
		f.question = goalRoomQuestion(t, s, graph.TaskRef{GoalID: "G-2", ID: "T-4"})
	case "wrong run":
		f.run++
	case "pending steer":
		_, err := s.AcceptDesignTurn(ctx, f.chat, DesignTurnInput{Text: "new direction", Mode: "steer", RequestID: "steer-answer"}, at)
		designError(t, err, nil)
	case "stopped":
		designError(t, s.StopDesignTurn(ctx, f.chat, f.turn, at), nil)
	case "answered by tell":
		designError(t, s.CheckTaskAnswers(ctx, f.turn, f.run, []TaskAnswer{{Question: f.question, Text: "answer"}}), nil)
		designError(t, s.Tell(ctx, f.ref, "already accepted", "human"), nil)
	}
	return f
}

func checkTaskAnswerReject(t *testing.T, state string) {
	s := newStore(t)
	f := setInvalidTaskAnswer(t, s, newTaskAnswer(t, s), state)
	ctx, at := t.Context(), designAt()
	answers := []TaskAnswer{{Question: f.question, Text: "answer"}}
	before := goalUpdateSnapshot(t, s)
	if err := s.CheckTaskAnswers(ctx, f.turn, f.run, answers); err == nil {
		t.Fatal("invalid read check accepted", state)
	} else if state == "answered by tell" && err.Error() != "task question already answered by another input" {
		t.Fatal("read check lost conflicting answer cause", err)
	}
	err := s.AnswerDesignTurn(ctx, f.turn, f.run, "reply", DesignTurnMeta{TaskAnswers: answers}, at)
	if err == nil {
		t.Fatal("invalid answer accepted", state)
	}
	if state != "pending steer" && before != goalUpdateSnapshot(t, s) {
		t.Fatal("rejected answer changed durable state", state)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE source_turn IS NOT NULL`, 0)
	turn, readErr := s.DesignTurn(ctx, f.turn)
	designError(t, readErr, nil)
	if state == "pending steer" {
		designError(t, err, ErrDesignSteered)
	} else if turn.Answer != "" {
		t.Fatal("rejected answer completed turn", turn)
	}
}

func checkTaskAnswerInvalid(t *testing.T) {
	for _, state := range []string{"blank", "zero", "negative", "invalid UTF-8", "duplicate"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			f := newTaskAnswer(t, s)
			answers := []TaskAnswer{{Question: f.question, Text: "answer"}}
			switch state {
			case "blank":
				answers[0].Text = " \n"
			case "zero":
				answers[0].Question = 0
			case "negative":
				answers[0].Question = -1
			case "invalid UTF-8":
				answers[0].Text = string([]byte{0xff})
			case "duplicate":
				answers = append(answers, answers[0])
			}
			before := decisionViewSourceState(t, s, f.chat)
			if err := s.CheckTaskAnswers(context.Background(), f.turn, f.run, answers); err == nil {
				t.Fatal("malformed answers passed read check")
			}
			if err := s.AnswerDesignTurn(context.Background(), f.turn, f.run, "reply", DesignTurnMeta{TaskAnswers: answers}, designAt()); err == nil {
				t.Fatal("malformed answers accepted")
			}
			if !reflect.DeepEqual(before, decisionViewSourceState(t, s, f.chat)) {
				t.Fatal("malformed answers changed inputs or turn")
			}
		})
	}
}

func checkTaskAnswerState(t *testing.T, state string) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	query := map[string]string{
		"user_stop":            `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='G-1' AND id='T-1'`,
		"answer_wait":          `UPDATE tasks SET status='paused',pause_reason='answer_wait',execution_selected=1 WHERE goal_id='G-1' AND id='T-1'`,
		"deselected":           `UPDATE tasks SET execution_selected=0 WHERE goal_id='G-1' AND id='T-1'`,
		"interrupted question": `UPDATE runs SET status='interrupted' WHERE goal_id='G-1' AND task_id='T-1' AND stage='implement'`,
	}[state]
	_, err := s.db.Exec(query)
	designError(t, err, nil)
	ctx := context.Background()
	before, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	id := completeTaskAnswer(t, s, f.turn, f.run, f.question, "human answer")
	checkTaskAnswerSource(t, s, f, f.question, id, "human answer")
	after, err := s.Task(ctx, f.ref)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("answer changed execution policy", before, after)
	}
}
