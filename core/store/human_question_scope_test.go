package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkHumanQuestionScope(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	at := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	other := graph.TaskRef{GoalID: ref.GoalID, ID: "b"}
	if _, err := s.db.Exec(`UPDATE tasks SET attempt=1,status='running' WHERE goal_id=? AND id=?`, other.GoalID, other.ID); err != nil {
		t.Fatal(err)
	}
	otherRun := humanQuestionRun(t, s, other, "implement", 1, at)
	otherQuestion := taskWaitQuestion(t, s, otherRun, at)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	run := humanQuestionRun(t, s, ref, "implement", 1, at)
	question := taskWaitQuestion(t, s, run, at)
	humanQuestionActive(t, s)
	ctx := context.Background()
	wait, err := s.BeginAnswerWait(ctx, run, at, time.Hour)
	if err != nil || wait.ID != question {
		t.Fatal(wait, err)
	}
	chat, _, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	for _, count := range []int{24, 80} {
		seedHumanQuestionNoise(t, s, graph.TaskRef{GoalID: ref.GoalID, ID: "goal-review"}, count)
		if _, err := s.db.Exec(`ANALYZE`); err != nil {
			t.Fatal(err)
		}
		checkHumanQuestionCurrentWait(t, s, ref, question, wait)
		if found, err := s.HasHumanQuestion(ctx, run); err != nil || !found {
			t.Fatal(found, err)
		}
		if got, err := s.BeginAnswerWait(ctx, run, at.Add(time.Minute), time.Hour); err != nil || got != wait {
			t.Fatal(got, err)
		}
		if got, err := s.AnswerWaitInput(ctx, ref); err != nil || got != 0 {
			t.Fatal(got, err)
		}
		checkHumanQuestionPlans(t, s, ref, run, question, chat)
	}
	if err := s.Tell(ctx, ref, "target answer", "human"); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE goal_id='g' AND task_id='a' AND kind='human_answer' AND source_question=%d`, question), 1)
	inputCount(t, s.db, fmt.Sprintf(`SELECT COUNT(*) FROM task_inputs WHERE source_question=%d`, otherQuestion), 0)
	if got, err := s.AnswerWaitInput(ctx, ref); err != nil || got == 0 {
		t.Fatal(got, err)
	}
}

func seedHumanQuestionNoise(t *testing.T, s *Store, ref graph.TaskRef, count int) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for range count {
		var parent int64
		for _, stage := range []string{"implement", "implement", "advisor"} {
			goal, task := ref.GoalID, ref.ID
			if parent != 0 {
				goal, task = LanesGoal, LanesTask
			}
			res, err := tx.Exec(`INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at,parent_run) VALUES(?,?,1,1,?,'running','2026-01-01T00:00:00Z',NULLIF(?,0))`, goal, task, stage, parent)
			if err != nil {
				t.Fatal(err)
			}
			parent, err = res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			for _, note := range []string{`{"operator_action":{"action":"retry"}}`, `{"human_question":{"summary":"unrelated"}}`, `{"advisor_question":"unrelated"}`} {
				if _, err := tx.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note',?)`, parent, note); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := tx.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','model_request',json_object('Items',json_array(),'Instructions',?))`, parent, strings.Repeat("unrelated ", 1024)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func checkHumanQuestionPlans(t *testing.T, s *Store, ref graph.TaskRef, run, question, chat int64) {
	bindings := strings.NewReplacer("NEW.run_id", "?1", "NEW.payload", "?2", "NEW.at", "?3", "NEW.seq", "?4")
	trigger := bindings.Replace(taskInputInsertSQL())
	for _, row := range []struct {
		name, query string
		args        []any
	}{
		{"list", humanQuestionsListSQL, []any{ref.GoalID, ref.ID}},
		{"has", humanQuestionQuery(), []any{run}},
		{"current writer", answerWaitCurrentSQL, []any{run}},
		{"prior writer", answerWaitPriorSQL, []any{run, question}},
		{"wait", taskAnswerWaitSQL, []any{ref.GoalID, ref.ID}},
		{"answer input", answerWaitInputSQL, []any{ref.GoalID, ref.ID}},
		{"display writer", humanQuestionsSQL(humanTaskSQL) + taskQuestionSourceSQL, []any{ref.GoalID, ref.ID, question}},
		{"reset writer", humanQuestionsSQL(humanTaskSQL) + taskQuestionResetSQL, []any{ref.GoalID, ref.ID, chat}},
		{"trigger", trigger, []any{run, `{"operator_message":{"text":"answer"}}`, "2026-01-01T00:00:00Z", 999999}},
		{"chat answer trigger", bindings.Replace(taskChatAnswerInputSQL()), []any{run, fmt.Sprintf(`{"task_chat_answer":{"chat":%d,"question":%d,"text":"answer"}}`, chat, question), "2026-01-01T00:00:00Z", 999999}},
	} {
		t.Run(row.name, func(t *testing.T) { checkHumanQuestionPlan(t, s.db, row.query, row.args...) })
	}
}

func humanQuestionPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	ownerSeed, bounded := -1, false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
		if detail == "MATERIALIZE run_owners" || detail == "CO-ROUTINE run_owners" {
			ownerSeed, bounded = id, false
		}
		if strings.Contains(detail, "runs_task (goal_id=? AND task_id=?)") {
			bounded = true
		}
		if detail == "RECURSIVE STEP" && parent == ownerSeed && !bounded {
			t.Error("root set was not limited to the target Task before recursion")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan
}

func checkHumanQuestionPlan(t *testing.T, db *sql.DB, query string, args ...any) {
	plan := humanQuestionPlan(t, db, query, args...)
	t.Log(plan)
	if strings.Contains(plan, "SEARCH r USING AUTOMATIC") {
		t.Error("automatic parent index reads unrelated runs")
	}
	if strings.Contains(plan, "run_owners") && !strings.Contains(plan, "runs_parent (parent_run=?)") {
		t.Error("indexed descendant lookup missing")
	}
	if !strings.Contains(plan, "run_owners") && !strings.Contains(plan, "SEARCH runs USING INTEGER PRIMARY KEY") {
		t.Error("ancestor lookup must start at the given run primary key")
	}
	for _, detail := range strings.Split(plan, "\n") {
		if strings.Contains(detail, "events_kind") || strings.Contains(detail, "SCAN events") || detail == "SCAN e" || detail == "SCAN next" {
			t.Errorf("unscoped event lookup: %s", detail)
		}
	}
}
