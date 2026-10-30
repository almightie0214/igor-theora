package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkRetroQuestions(t *testing.T) {
	t.Run("acceptance boundaries and durable history", checkRetroQuestionHistory)
	t.Run("ordered evidence cap", checkRetroQuestionRuns)
}

func checkRetroQuestionHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retro.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx := context.Background()
	ref, parent, rejected, body := taskPostAdvisor(t, s)
	retroTaskRow(t, s, "g", "wait", "ready", 20, `[]`)
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "wait", Stage: "implement", StartedAt: retroAt(10), FinishedAt: retroAt(20), Status: "failed", Failure: graph.Failure("needs_input")})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "wait", Stage: "maestro", StartedAt: retroAt(30), FinishedAt: retroAt(40), Result: `{"action":"escalate","category":"login"}`})
	retroRunRow(t, s, Run{GoalID: "g", TaskID: "wait", Stage: "prepare", StartedAt: retroAt(80)})
	before := retroRead(t, s)
	for _, key := range []string{"escalations", "escalations@login", "escalations@account", "escalations@outcome"} {
		retroValue(t, before, key, 0)
		retroIDs(t, before, key)
	}
	retroValue(t, before, "maestro_wait_min.sum", 60)
	if _, _, err := finishTaskPost(s, ctx, rejected, strings.Replace(body, `"login"`, `"technical"`, 1)); err == nil {
		t.Fatal("거부될 범주를 수용")
	}
	var ids []int64
	var chat int64
	for i, row := range []struct {
		category string
		minute   int
	}{
		{"login", -1}, {"login", 0}, {"account", 10}, {"outcome", 20}, {"login", 599}, {"outcome", 600},
	} {
		child, result := retroQuestionAdvisor(t, s, parent, fmt.Sprint(i), row.category)
		question, room, err := s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, retroAt(row.minute), "", "sandbox", taskQuestionBody)
		designError(t, err, nil)
		if question == 0 || room == 0 {
			t.Fatal("정본 또는 표시가 없음", question, room)
		}
		if i > 0 && i < 5 {
			ids = append(ids, child.ID)
		}
		chat = room
		q, c, err := s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, Usage{}, retroAt(300), "", "sandbox", taskQuestionBody)
		designError(t, err, nil)
		if q != question || c != room {
			t.Fatal("재처리가 수용 seq를 변경", q, c)
		}
	}
	old, result := retroQuestionAdvisor(t, s, parent, "old", "")
	designError(t, s.FinishAdvisor(ctx, old.ID, "succeeded", "", result, Usage{}, retroAt(40)), nil)
	unlinked, result := retroQuestionAdvisor(t, s, parent, "unlinked", "login")
	designError(t, s.FinishRun(ctx, unlinked.ID, "succeeded", "", result, Usage{}, retroAt(50)), nil)
	baseline := checkRetroQuestionRead(t, s, ids)
	for key, metric := range before.Values {
		if !strings.HasPrefix(key, "escalations") && !reflect.DeepEqual(metric, baseline.Values[key]) {
			t.Errorf("기존 지표 변경 %s: %+v -> %+v", key, metric, baseline.Values[key])
		}
	}
	shifted, err := s.RetroMetrics(ctx, retroAt(0).Add(time.Nanosecond), retroAt(600).Add(time.Nanosecond), nil)
	designError(t, err, nil)
	retroValue(t, shifted, "escalations", 4)
	retroValue(t, shifted, "escalations@login", 1)
	retroValue(t, shifted, "escalations@outcome", 2)
	designError(t, s.Tell(ctx, ref, "기간 전 질문 답", "human"), nil)
	designError(t, s.Tell(ctx, ref, "기간 안 질문 답", "human"), nil)
	inputCount(t, s.db, `SELECT count(*) FROM task_inputs WHERE kind='human_answer'`, 2)
	checkRetroQuestionRead(t, s, ids)
	humanQuestionBeginExecution(t, s, ref, "retry", retroAt(601))
	checkRetroQuestionRead(t, s, ids)
	_, err = s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, chat), nil)
	inputCount(t, s.db, `SELECT count(*) FROM design_turns`, 0)
	checkRetroQuestionRead(t, s, ids)
	designError(t, s.Close(), nil)
	s, err = OpenReadOnly(path)
	designError(t, err, nil)
	defer s.Close()
	checkRetroQuestionRead(t, s, ids)
}

func retroQuestionAdvisor(t *testing.T, s *Store, parent int64, call, category string) (Run, string) {
	ctx := context.Background()
	source, err := s.RecordAdvisorQuestion(ctx, parent, call, "선택 필요", "상황", designAt())
	designError(t, err, nil)
	child, err := s.StartAdvisor(ctx, parent, source.Seq, "question", source.Payload, designAt())
	designError(t, err, nil)
	var result string
	if category == "" {
		result = fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"이전 질문","instruction":"선택","reason":"이유"}`, source.Seq)
	} else {
		result = fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":%q,"need":"선택","reason":"이유","recommendation":"답"}`, source.Seq, category)
	}
	return child, result
}

func checkRetroQuestionRead(t *testing.T, s *Store, ids []int64) Metrics {
	var before, after int64
	designError(t, s.db.QueryRow(`SELECT total_changes()`).Scan(&before), nil)
	m := retroRead(t, s)
	designError(t, s.db.QueryRow(`SELECT total_changes()`).Scan(&after), nil)
	if after != before {
		t.Fatal("읽기 계산이 저장 자료를 변경", before, after)
	}
	retroValue(t, m, "escalations", 4)
	retroValue(t, m, "escalations@login", 2)
	retroValue(t, m, "escalations@account", 1)
	retroValue(t, m, "escalations@outcome", 1)
	retroIDs(t, m, "escalations", ids...)
	retroIDs(t, m, "escalations@login", ids[0], ids[3])
	retroIDs(t, m, "escalations@account", ids[1])
	retroIDs(t, m, "escalations@outcome", ids[2])
	return m
}

func checkRetroQuestionRuns(t *testing.T) {
	s := newStore(t)
	_, parent, _, _ := taskPostAdvisor(t, s)
	var children []Run
	var results []string
	var ids []int64
	for i := 0; i < 23; i++ {
		child, result := retroQuestionAdvisor(t, s, parent, fmt.Sprint(i), "login")
		children = append(children, child)
		results = append(results, result)
		ids = append(ids, child.ID)
	}
	for i := len(children) - 1; i >= 0; i-- {
		_, _, err := s.FinishTaskAdvisor(context.Background(), children[i].ID, "succeeded", "", results[i], Usage{}, retroAt(10), "", "sandbox", taskQuestionBody)
		designError(t, err, nil)
	}
	m := retroRead(t, s)
	for _, name := range []string{"escalations", "escalations@login"} {
		retroValue(t, m, name, 23)
		retroIDs(t, m, name, ids[:20]...)
	}
}
