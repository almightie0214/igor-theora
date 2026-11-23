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
	ctx := context.Background()
	wait, err := s.BeginAnswerWait(ctx, run, at, time.Hour)
	if err != nil || wait.ID != question {
		t.Fatal(wait, err)
	}
	chat, _, err := s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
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
			if _, err := tx.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note','{"operator_action":{"action":"reopen"}}')`, parent); err != nil {
				t.Fatal(err)
			}
			if stage == "advisor" {
				_, err = tx.Exec(`INSERT INTO human_questions(advisor_run,goal_id,task_id,summary,instruction,reason,at) VALUES(?,?,?,'unrelated','unrelated','unrelated','2026-01-01T00:00:00Z')`, parent, ref.GoalID, ref.ID)
			} else {
				_, err = tx.Exec(`INSERT INTO advisor_questions(run_id,call_id,question,at) VALUES(?,'noise','unrelated','2026-01-01T00:00:00Z')`, parent)
			}
			if err != nil {
				t.Fatal(err)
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
	for _, row := range []struct {
		name, query string
		args        []any
	}{
		{"list", humanQuestionsListSQL, []any{ref.GoalID, ref.ID}},
		{"board", humanQuestionsByTaskSQL, nil},
		{"has", humanQuestionQuery(), []any{run}},
		{"current writer", answerWaitCurrentSQL, []any{run}},
		{"wait", taskAnswerWaitSQL, []any{ref.GoalID, ref.ID}},
		{"answer input", answerWaitInputSQL, []any{ref.GoalID, ref.ID}},
		{"display writer", humanQuestionsSQL(humanTaskSQL) + taskQuestionSourceSQL, []any{ref.GoalID, ref.ID, question}},
		{"reset writer", humanQuestionsSQL(humanGoalTasksSQL) + taskQuestionResetSQL, []any{ref.GoalID, chat}},
	} {
		t.Run(row.name, func(t *testing.T) { checkHumanQuestionExecutionPlan(t, s.db, row.query, row.args...) })
	}
}

type queryPlanNode struct {
	id, parent int
	detail     string
}

func readQueryPlan(t *testing.T, db *sql.DB, query string, args ...any) ([]queryPlanNode, string) {
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var nodes []queryPlanNode
	var plan strings.Builder
	ownerSeed, bounded := -1, false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, queryPlanNode{id: id, parent: parent, detail: detail})
		plan.WriteString(detail)
		plan.WriteByte('\n')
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
	return nodes, plan.String()
}

func humanQuestionPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	_, plan := readQueryPlan(t, db, query, args...)
	return plan
}

func checkHumanQuestionPlan(t *testing.T, db *sql.DB, query string, args ...any) {
	checkHumanQuestionPlanText(t, humanQuestionPlan(t, db, query, args...))
}

func checkHumanQuestionExecutionPlan(t *testing.T, db *sql.DB, query string, args ...any) {
	nodes, plan := readQueryPlan(t, db, query, args...)
	checkHumanQuestionPlanText(t, plan)
	checkExecutionRunsRecursiveStep(t, nodes)
	checkReopenEventsMaterialized(t, nodes)
}

func checkHumanQuestionPlanText(t *testing.T, plan string) {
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

func checkExecutionRunsRecursiveStep(t *testing.T, nodes []queryPlanNode) {
	execNodes := map[int]bool{}
	children := map[int][]queryPlanNode{}
	for _, n := range nodes {
		if n.detail == "MATERIALIZE execution_runs" || n.detail == "CO-ROUTINE execution_runs" {
			execNodes[n.id] = true
		}
		children[n.parent] = append(children[n.parent], n)
	}
	steps := 0
	for _, n := range nodes {
		if n.detail != "RECURSIVE STEP" || !execNodes[n.parent] {
			continue
		}
		steps++
		checkRecursiveStepChildren(t, children[n.id])
	}
	if steps == 0 {
		t.Error("execution_runs recursive step missing from query plan")
	}
}

func checkRecursiveStepChildren(t *testing.T, kids []queryPlanNode) {
	scans, parentSearches := 0, 0
	for _, kid := range kids {
		switch {
		case strings.HasPrefix(kid.detail, "SCAN "):
			scans++
		case strings.HasPrefix(kid.detail, "SEARCH ") && strings.Contains(kid.detail, "runs_parent (parent_run=?)"):
			parentSearches++
		default:
			t.Errorf("unexpected execution_runs recursive step child: %s", kid.detail)
		}
	}
	if scans != 1 || parentSearches != 1 || len(kids) != 2 {
		t.Errorf("execution_runs recursive step must have one queue scan and one runs_parent search, got %v", kids)
	}
}

func checkReopenEventsMaterialized(t *testing.T, nodes []queryPlanNode) {
	byID := make(map[int]queryPlanNode, len(nodes))
	for _, n := range nodes {
		byID[n.id] = n
	}
	reads := 0
	for _, n := range nodes {
		if !isEventsPlanLine(n.detail) {
			continue
		}
		reads++
		parent := byID[n.parent]
		if parent.detail != "MATERIALIZE reopen_bounds" {
			t.Errorf("events lookup %q has direct parent %q, want MATERIALIZE reopen_bounds", n.detail, parent.detail)
		}
	}
	if reads == 0 {
		t.Error("reopen boundary events lookup missing from query plan")
	}
}

func isEventsPlanLine(detail string) bool {
	return strings.Contains(detail, "events_") ||
		strings.HasPrefix(detail, "SEARCH events ") ||
		strings.HasPrefix(detail, "SEARCH e ") ||
		detail == "SCAN events" || strings.HasPrefix(detail, "SCAN events ") ||
		detail == "SCAN e" || strings.HasPrefix(detail, "SCAN e ")
}
