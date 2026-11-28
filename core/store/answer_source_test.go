package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAnswerSource(t *testing.T) {
	t.Run("question to answer range with follow-up, attachments and filtering", checkAnswerSourceRange)
	t.Run("missing or later question turn falls back to source turn", checkAnswerSourceFallback)
	t.Run("none and gone errors", checkAnswerSourceErrors)
}

func checkAnswerSourceRange(t *testing.T) {
	s, path := newExecutionStore(t)
	ref, _, question := humanQuestionTask(t, s)
	ctx, at := t.Context(), designAt()

	before, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{GoalID: ref.GoalID, Text: "before question", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	beforeRun := claimAnswerSourceTurn(t, s, before.ChatID, before.ID, before.EditVersion)
	designError(t, s.AnswerDesignTurn(ctx, before.ID, beforeRun, "before reply", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, beforeRun, "succeeded", "", "", at), nil)

	chat, qTurn, err := s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	if chat != before.ChatID {
		t.Fatalf("question chat=%d; want=%d", chat, before.ChatID)
	}

	followUp, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{
		Text:           "되물음 원문",
		AcceptsChoices: true,
		Attachments: []DesignAttachment{
			{Name: "notes.txt", Mime: "text/plain", Data: []byte("n")},
			{Name: "log.txt", Mime: "text/plain", Data: []byte("l")},
		},
	}, at)
	designError(t, err, nil)
	followRun := claimAnswerSourceTurn(t, s, chat, followUp.ID, followUp.EditVersion)
	designError(t, s.AnswerDesignTurn(ctx, followUp.ID, followRun, "정확도와 속도 중 무엇이 우선인가요?", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, followRun, "succeeded", "", "", at), nil)

	// Cancelled and non-conversation turns inside the range must be excluded.
	_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,delivery,text,answer,created_at) VALUES(?,'','cancelled','cancelled text','cancelled reply',?)`, chat, timestamp(at))
	designError(t, err, nil)
	_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,delivery,text,answer,created_at) VALUES(?,'review','done','review prompt','review reply',?)`, chat, timestamp(at))
	designError(t, err, nil)

	choice, err := s.AnswerDesignChoice(ctx, chat, followUp.ID, []DesignAnswer{{OptionID: "a", Text: "정확도 위주로 가"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "choice-answer"}, at)
	designError(t, err, nil)
	choiceRun := claimAnswerSourceTurn(t, s, chat, choice.ID, choice.EditVersion)
	designError(t, s.AnswerDesignTurn(ctx, choice.ID, choiceRun, "확인했습니다. 마지막 첨부도 볼게요.", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, choiceRun, "succeeded", "", "", at), nil)

	finalTurn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{
		Text:        "정확도 위주로 가",
		Attachments: []DesignAttachment{{Name: "final.txt", Mime: "text/plain", Data: []byte("f")}},
	}, at)
	designError(t, err, nil)
	finalRun := claimAnswerSourceTurn(t, s, chat, finalTurn.ID, finalTurn.EditVersion)
	inputID := completeTaskAnswer(t, s, finalTurn.ID, finalRun, question, "설계자 해석 본문")
	designError(t, s.FinishRun(ctx, finalRun, "succeeded", "", "", at), nil)

	after, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after answer"}, at)
	designError(t, err, nil)
	afterRun := claimAnswerSourceTurn(t, s, chat, after.ID, after.EditVersion)
	designError(t, s.AnswerDesignTurn(ctx, after.ID, afterRun, "after reply", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, afterRun, "succeeded", "", "", at), nil)

	statements := wrapWriterWait(t, s, path, nil, nil)
	*statements = 0
	got, err := s.AnswerSource(ctx, ref.GoalID, inputID)
	designError(t, err, nil)
	if *statements > 5 { // BEGIN + 3 queries + COMMIT
		t.Fatalf("AnswerSource ran %d SQL statements; want <= 5", *statements)
	}
	want := AnswerSource{
		Chat:     chat,
		Question: question,
		Input:    inputID,
		From:     qTurn,
		To:       finalTurn.ID,
		Entries: []AnswerEntry{
			{Turn: qTurn, Role: "question", Text: taskQuestionBody},
			{Turn: followUp.ID, Role: "human", Text: "되물음 원문", Attachments: []string{"notes.txt", "log.txt"}},
			{Turn: followUp.ID, Role: "designer", Text: "정확도와 속도 중 무엇이 우선인가요?"},
			{Turn: choice.ID, Role: "human", Text: choice.Text},
			{Turn: choice.ID, Role: "designer", Text: "확인했습니다. 마지막 첨부도 볼게요."},
			{Turn: finalTurn.ID, Role: "human", Text: "정확도 위주로 가", Attachments: []string{"final.txt"}},
			{Turn: finalTurn.ID, Role: "designer", Text: "접수"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("AnswerSource:\n got=%+v\nwant=%+v", got, want)
	}
	checkAnswerSourceJSON(t, got)
	checkAnswerSourcePlans(t, s, chat, question, qTurn, finalTurn.ID, inputID)
}

func checkAnswerSourceJSON(t *testing.T, src AnswerSource) {
	t.Helper()
	raw, err := json.Marshal(src)
	designError(t, err, nil)
	var wire map[string]any
	designError(t, json.Unmarshal(raw, &wire), nil)
	for _, key := range []string{"chat", "question", "input", "from", "to", "entries"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("missing JSON key %q in %s", key, raw)
		}
	}
	entries, ok := wire["entries"].([]any)
	if !ok || len(entries) == 0 {
		t.Fatalf("entries JSON: %s", raw)
	}
	first := entries[0].(map[string]any)
	for _, key := range []string{"turn", "role", "text"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("missing entry JSON key %q in %s", key, raw)
		}
	}
	if _, has := first["attachments"]; has {
		t.Fatalf("question entry should omit empty attachments: %s", raw)
	}
	second := entries[1].(map[string]any)
	if !reflect.DeepEqual(second["attachments"], []any{"notes.txt", "log.txt"}) {
		t.Fatalf("entry attachments JSON=%v", second["attachments"])
	}
}

func checkAnswerSourcePlans(t *testing.T, s *Store, chat, question, from, to, input int64) {
	t.Helper()
	for _, row := range []struct {
		query string
		args  []any
		want  []string
	}{
		{answerSourceInputSQL, []any{input}, []string{"SEARCH i USING INTEGER PRIMARY KEY", "SEARCH t USING INTEGER PRIMARY KEY"}},
		{answerSourceQuestionSQL, []any{question, chat, to}, []string{"SEARCH design_turns USING INDEX task_chat_question"}},
		{answerSourceTurnsSQL, []any{chat, from, to}, []string{"SEARCH t USING INDEX design_turns_chat", "SEARCH a USING INDEX design_attachments_turn"}},
	} {
		rows, err := s.db.Query(`EXPLAIN QUERY PLAN `+row.query, row.args...)
		designError(t, err, nil)
		var plans strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var plan string
			designError(t, rows.Scan(&id, &parent, &unused, &plan), nil)
			fmt.Fprintln(&plans, plan)
		}
		designError(t, rows.Err(), nil)
		designError(t, rows.Close(), nil)
		for _, want := range row.want {
			if !strings.Contains(plans.String(), want) {
				t.Errorf("plan missing %q:\n%s", want, plans.String())
			}
		}
	}
}

func checkAnswerSourceFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		laterTurn bool
	}{
		{"no question turn", false},
		{"question turn after source turn", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref, _, question := humanQuestionTask(t, s)
			ctx, at := t.Context(), designAt()

			prior, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{GoalID: ref.GoalID, Text: "earlier chat", ScopeMode: "sandbox"}, at)
			designError(t, err, nil)
			priorRun := claimAnswerSourceTurn(t, s, prior.ChatID, prior.ID, prior.EditVersion)
			designError(t, s.AnswerDesignTurn(ctx, prior.ID, priorRun, "earlier reply", DesignTurnMeta{}, at), nil)
			designError(t, s.FinishRun(ctx, priorRun, "succeeded", "", "", at), nil)

			turn, err := s.AcceptDesignTurn(ctx, prior.ChatID, DesignTurnInput{Text: "직접 답장"}, at)
			designError(t, err, nil)
			run := claimAnswerSourceTurn(t, s, prior.ChatID, turn.ID, turn.EditVersion)
			inputID := completeTaskAnswer(t, s, turn.ID, run, question, "해석")
			designError(t, s.FinishRun(ctx, run, "succeeded", "", "", at), nil)

			if tc.laterTurn {
				_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,kind,delivery,request_id,task_question_seq,text,answer,created_at,answered_at)
 VALUES(?,'task_question','done',?,?,'','late question',?,?)`, prior.ChatID, fmt.Sprintf("task-question:%d", question), question, timestamp(at), timestamp(at))
				designError(t, err, nil)
			}

			got, err := s.AnswerSource(ctx, ref.GoalID, inputID)
			designError(t, err, nil)
			want := AnswerSource{
				Chat:     prior.ChatID,
				Question: question,
				Input:    inputID,
				From:     turn.ID,
				To:       turn.ID,
				Entries: []AnswerEntry{
					{Turn: turn.ID, Role: "human", Text: "직접 답장"},
					{Turn: turn.ID, Role: "designer", Text: "접수"},
				},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("fallback AnswerSource:\n got=%+v\nwant=%+v", got, want)
			}
		})
	}
}

func checkAnswerSourceErrors(t *testing.T) {
	s := newStore(t)
	f := newTaskAnswer(t, s)
	ctx := t.Context()
	chatInput := completeTaskAnswer(t, s, f.turn, f.run, f.question, "해석")
	designError(t, s.FinishRun(ctx, f.run, "succeeded", "", "", designAt()), nil)

	otherRef := graph.TaskRef{GoalID: f.ref.GoalID, ID: "T-2"}
	_ = goalRoomQuestion(t, s, otherRef)
	designError(t, s.Tell(ctx, otherRef, "직접 tell 사람 답", "human"), nil)
	var tellAnswerID int64
	designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE goal_id=? AND task_id=? AND kind='human_answer'`, otherRef.GoalID, otherRef.ID).Scan(&tellAnswerID), nil)

	designError(t, s.Tell(ctx, otherRef, "일반 tell 지시", "human"), nil)
	var tellID int64
	designError(t, s.db.QueryRow(`SELECT id FROM task_inputs WHERE goal_id=? AND task_id=? AND kind='tell'`, otherRef.GoalID, otherRef.ID).Scan(&tellID), nil)

	addGoalText(t, s, seqGoal("other", "a"))

	for _, tc := range []struct {
		name  string
		goal  string
		input int64
		want  error
	}{
		{"other goal", "G-2", chatInput, ErrAnswerSourceNone},
		{"tell human answer without source turn", f.ref.GoalID, tellAnswerID, ErrAnswerSourceNone},
		{"plain tell input", f.ref.GoalID, tellID, ErrAnswerSourceNone},
		{"missing input id", f.ref.GoalID, 999999, ErrAnswerSourceNone},
		{"zero input id", f.ref.GoalID, 0, ErrAnswerSourceNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.AnswerSource(ctx, tc.goal, tc.input); !errors.Is(err, tc.want) {
				t.Fatalf("AnswerSource(%q, %d) err=%v; want %v", tc.goal, tc.input, err, tc.want)
			}
		})
	}

	t.Run("deleted source turn returns gone", func(t *testing.T) {
		_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id=?`, f.ref.GoalID)
		designError(t, err, nil)
		designError(t, s.DeleteDesignChat(ctx, f.chat), nil)
		if _, err := s.AnswerSource(ctx, f.ref.GoalID, chatInput); !errors.Is(err, ErrAnswerSourceGone) {
			t.Fatalf("deleted chat AnswerSource err=%v; want %v", err, ErrAnswerSourceGone)
		}
	})
}

func claimAnswerSourceTurn(t *testing.T, s *Store, chat, turn, version int64) int64 {
	t.Helper()
	ctx, at := t.Context(), designAt()
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	_, err = s.ClaimDesignQueue(ctx, chat, turn, version, run, at)
	designError(t, err, nil)
	return run
}
