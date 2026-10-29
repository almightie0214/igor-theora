package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

const splitChildren = `[{"id":"small","title":"Small","spec":"extract boundary","deps":["outside/parked"],"touches":["core/a.go"],"allowed":["core/"],"checks":[["go","test","./core/graph"]]},{"id":"next","title":"Next","spec":"use boundary","deps":["small"],"touches":["core/b.go"]}]`

func TestAttemptSplit(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new Goal review"
		if existing {
			name = "existing Goal review"
		}
		t.Run(name, func(t *testing.T) { checkAttemptSplitStored(t, existing) })
	}
	t.Run("refusals roll back", checkAttemptSplitRefusals)
	t.Run("source only transition", checkAttemptSplitTransition)
}

func newSplitStore(t *testing.T, path string, existing bool) (*Store, graph.TaskRef) {
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	outside := `{"id":"outside","title":"Outside","spec":"unrelated","tasks":[{"id":"old","title":"Old","spec":"done","touches":["old/"]},{"id":"parked","title":"Parked","spec":"wait","touches":["parked/"]},{"id":"other","title":"Other","spec":"independent","touches":["other/"]}]}`
	original := `{"id":"g","title":"Goal","spec":"original result","tasks":[{"id":"a","title":"Original","spec":"original outcome and completion tests","deps":["outside/old"],"touches":["core/"],"allowed":["core/"],"checks":[ ["go", "test", "./core/graph"] ],"brief":{"why":"why", "what":"<result>", "how":"how"}}%s]}`
	additional := ""
	if existing {
		additional = `,{"id":"before","title":"Before","spec":"keep","touches":["before/"]}`
	}
	original = strings.Replace(original, "%s", additional, 1)
	for _, data := range []string{outside, original} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	old := graph.TaskRef{GoalID: "outside", ID: "old"}
	moveTask(t, s, old, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, old, graph.Event{Kind: graph.AttemptMerged, Commit: "old-commit"})
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"g/a", "outside/other"}, ExpectedGeneration: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE goals SET priority=CASE WHEN id='g' THEN 3 ELSE 5 END WHERE id IN ('g','outside')`); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	return s, ref
}

func storedSplitChoice(t *testing.T, s *Store, ref graph.TaskRef, children string) (int64, int64) {
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	id := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
	event, err := s.RecordAttemptAdvice(ctx, ref, id, at)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, id, event.Seq, "failure", event.Payload, at)
	if err != nil {
		t.Fatal(err)
	}
	value := advisorValue{RequestID: event.Seq, Verdict: "split", CallID: "actual-split", Reason: "smaller prerequisites", Instruction: "retain outcome"}
	value.Split = json.RawMessage(`{"tasks":` + children + `,"integration_spec":"Integrate all children and run the original completion tests."}`)
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), Usage{}, at); err != nil {
		t.Fatal(err)
	}
	items, err := s.Decisions(ctx, ref)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	return id, items[0].Seq
}

func checkAttemptSplitStored(t *testing.T, existing bool) {
	path := filepath.Join(t.TempDir(), "split.sqlite3")
	s, ref := newSplitStore(t, path, existing)
	ctx := context.Background()
	original, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	source, decision := storedSplitChoice(t, s, ref, splitChildren)
	otherBefore := splitOtherState(t, s)
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetExecutionAutoStart(ctx, true, control.Generation); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyAttemptSplit(ctx, ref, source, decision, designAt()); err != nil {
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
	got, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	want := original
	want.Status, want.Spec = graph.Pending, original.Spec+"\n\nIntegrate all children and run the original completion tests."
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("original outcome/checks changed: got %+v want %+v", got, want)
	}
	checkAttemptSplitGraph(t, s)
	if splitOtherState(t, s) != otherBefore {
		t.Fatal("unrelated selection/order changed")
	}
	selectedReview := int64(1)
	if existing {
		selectedReview = 0
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM tasks WHERE goal_id='g' AND id='goal-review' AND execution_selected=1`, selectedReview)
	before := executionCommandSnapshot(t, s)
	if err := s.ApplyAttemptSplit(ctx, ref, source, decision, designAt()); err != nil {
		t.Fatal("duplicate", err)
	}
	if before != executionCommandSnapshot(t, s) {
		t.Fatal("duplicate split changed stored graph")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM events WHERE json_type(payload,'$.attempt_applied')='object'`, 1)
}

func checkAttemptSplitGraph(t *testing.T, s *Store) {
	ctx := context.Background()
	for _, id := range []string{"small", "next"} {
		task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: id})
		if err != nil || task.Status != graph.Pending || task.Attempt != 0 {
			t.Fatal(task, err)
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM tasks WHERE goal_id='g' AND id='`+id+`' AND execution_selected=1`, 1)
	}
	edges, err := s.Edges(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []graph.Edge{
		{GoalID: "g", FromGoal: "outside", From: "old", To: "a"},
		{GoalID: "g", FromGoal: "outside", From: "parked", To: "small"},
		{GoalID: "g", FromGoal: "g", From: "small", To: "next"},
		{GoalID: "g", FromGoal: "g", From: "small", To: "a"},
		{GoalID: "g", FromGoal: "g", From: "next", To: "a"},
		{GoalID: "g", FromGoal: "g", From: "a", To: "goal-review"},
		{GoalID: "g", FromGoal: "g", From: "small", To: "goal-review"},
		{GoalID: "g", FromGoal: "g", From: "next", To: "goal-review"},
	} {
		found := false
		for _, got := range edges {
			found = found || got == edge
		}
		if !found {
			t.Fatal("missing edge", edge, edges)
		}
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || review.Status != graph.Pending || !graph.CoversPath(review.Touches, "core/a.go") {
		t.Fatal(review, err)
	}
}

func splitOtherState(t *testing.T, s *Store) string {
	var data string
	err := s.db.QueryRow(`SELECT json_array(
 (SELECT json_group_array(json_array(goal_id,id,status,attempt,execution_selected,command_generation,seq)) FROM (SELECT * FROM tasks WHERE goal_id='outside' OR (goal_id='g' AND id='before') ORDER BY goal_id,id)),
 (SELECT json_group_array(json_array(id,first_request_order,priority,seq)) FROM (SELECT * FROM goals ORDER BY id)))`).Scan(&data)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkAttemptSplitRefusals(t *testing.T) {
	for _, row := range []struct {
		name, children, mutation              string
		compare, wrongSource, missingDecision bool
	}{
		{name: "duplicate ids", children: strings.TrimSuffix(splitChildren, "]") + `,{"id":"small","title":"Again","spec":"same","touches":["core/"]}]`},
		{name: "id collision", children: `[{"id":"before","title":"Again","spec":"replace","touches":["core/"]}]`},
		{name: "other failure decision", wrongSource: true},
		{name: "missing decision", missingDecision: true},
		{name: "local cycle", children: strings.Replace(splitChildren, `outside/parked`, `a`, 1)},
		{name: "cross Goal cycle", mutation: `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('outside','g','a','parked')`},
		{name: "done", mutation: `UPDATE tasks SET status='done',merged_commit='done' WHERE goal_id='g' AND id='a'`},
		{name: "review started", mutation: `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES('g','goal-review',0,0,'goal_review','running','2026-01-01T00:00:00Z')`},
		{name: "Task definition", mutation: `UPDATE tasks SET spec='changed' WHERE goal_id='g' AND id='a'`},
		{name: "Goal definition", mutation: `UPDATE goals SET spec='changed' WHERE id='g'`},
		{name: "generation", mutation: `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`},
		{name: "stop", mutation: `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`},
		{name: "compare", compare: true},
		{name: "other Goal addition", children: `[{"id":"small","goal_id":"outside","title":"bad","spec":"bad","touches":["core/"]}]`},
		{name: "automatic review supplied", children: `[{"id":"goal-review","title":"bad","spec":"bad","touches":["core/"]}]`},
		{name: "applied note error", mutation: `CREATE TRIGGER deny_split BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.attempt_applied')='object' BEGIN SELECT RAISE(ABORT,'note failed'); END`},
		{name: "selection error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF execution_selected ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'selection failed'); END`},
		{name: "generation error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'generation failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "refuse.sqlite3"), true)
			if row.compare {
				if _, err := s.db.Exec(`UPDATE tasks SET compare='fixed arm' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			children := row.children
			if children == "" {
				children = splitChildren
			}
			source, decision := storedSplitChoice(t, s, ref, children)
			if row.wrongSource {
				source = newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
			}
			if row.missingDecision {
				decision--
			}
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			before := executionCommandSnapshot(t, s)
			if err := s.ApplyAttemptSplit(context.Background(), ref, source, decision, designAt()); err == nil {
				t.Fatal("invalid split accepted")
			}
			if before != executionCommandSnapshot(t, s) {
				t.Fatal("partial split persisted")
			}
		})
	}
}

func checkAttemptSplitTransition(t *testing.T) {
	s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "source.sqlite3"), false)
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptSplit})
	if err != nil {
		t.Fatal(err)
	}
	before := executionCommandSnapshot(t, s)
	if err := s.ApplyTransition(context.Background(), ref, tr, designAt()); err == nil {
		t.Fatal("unowned split transition accepted")
	}
	if before != executionCommandSnapshot(t, s) {
		t.Fatal("unowned split changed state")
	}
}
