package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

const splitChildren = `[{"title":"Small","spec":"extract boundary","deps":["G-1/T-2"],"touches":["core/a.go"],"allowed":["core/"],"checks":[["go","test","./core/graph"]]},{"title":"Next","spec":"use boundary","deps":["1"],"touches":["core/b.go"]}]`

func TestAttemptSplit(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new Goal review"
		if existing {
			name = "existing Goal review"
		}
		t.Run(name, func(t *testing.T) { checkAttemptSplitStored(t, existing) })
	}
	t.Run("spec integration layer", checkAttemptSplitSpecLayers)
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
	outside := `{"title":"Outside","spec":"unrelated","tasks":[{"title":"Old","spec":"done","touches":["old/"]},{"title":"Parked","spec":"wait","touches":["parked/"]},{"title":"Other","spec":"independent","touches":["other/"]}]}`
	original := `{"title":"Goal","spec":"original result","tasks":[{"title":"Original","spec":"original outcome and completion tests","deps":["G-1/T-1"],"touches":["core/"],"allowed":["core/"],"checks":[ ["go", "test", "./core/graph"] ],"brief":{"why":"why", "what":"<result>", "how":"how"}}%s]}`
	additional := ""
	if existing {
		additional = `,{"title":"Before","spec":"keep","touches":["before/"]}`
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
	old := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	moveTask(t, s, old, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, old, graph.Event{Kind: graph.AttemptMerged, Commit: "old-commit"})
	if _, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "tasks", Action: "start", Targets: []string{"G-2/T-5", "G-1/T-3"}, ExpectedGeneration: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE goals SET priority=CASE WHEN id='G-2' THEN 3 ELSE 5 END WHERE id IN ('G-2','G-1')`); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "G-2", ID: "T-5"}
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	return s, ref
}

func storedSplitChoice(t *testing.T, s *Store, ref graph.TaskRef, children string) (int64, int64) {
	return storedSplitChoiceSpec(t, s, ref, children, "Integrate all children and run the original completion tests.")
}

func storedSplitChoiceSpec(t *testing.T, s *Store, ref graph.TaskRef, children, integration string) (int64, int64) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	id := newAttemptSource(t, s, ref, Run{Stage: "capture", Attempt: task.Attempt}, "failed", graph.EmptyCandidate, "{}")
	event, err := s.RecordAttemptAdvice(ctx, ref, id, at)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.StartAdvisor(ctx, id, event.SourceRun, "failure", adviceJSON(event), at)
	if err != nil {
		t.Fatal(err)
	}
	rawIntegration, err := json.Marshal(integration)
	if err != nil {
		t.Fatal(err)
	}
	value := advisorValue{RequestID: event.SourceRun, Verdict: "split", CallID: "actual-split", Reason: "smaller prerequisites", Instruction: "retain outcome"}
	value.Split = json.RawMessage(`{"tasks":` + children + `,"integration_spec":` + string(rawIntegration) + `}`)
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), at); err != nil {
		t.Fatal(err)
	}
	items, err := s.Decisions(ctx, ref)
	if err != nil || len(items) == 0 {
		t.Fatal(items, err)
	}
	return id, items[len(items)-1].Seq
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
	otherBefore := splitOtherState(t, s, existing)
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
	checkAttemptSplitGraph(t, s, existing)
	if splitOtherState(t, s, existing) != otherBefore {
		t.Fatal("unrelated selection/order changed")
	}
	reviewID := "T-8"
	selectedReview := int64(1)
	if existing {
		reviewID = "T-7"
		selectedReview = 0
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM tasks WHERE goal_id='G-2' AND id='`+reviewID+`' AND execution_selected=1`, selectedReview)
	before := executionCommandSnapshot(t, s)
	if err := s.ApplyAttemptSplit(ctx, ref, source, decision, designAt()); err != nil {
		t.Fatal("duplicate", err)
	}
	if before != executionCommandSnapshot(t, s) {
		t.Fatal("duplicate split changed stored graph")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM attempt_advice WHERE applied_decision IS NOT NULL`, 1)
}

func checkAttemptSplitGraph(t *testing.T, s *Store, existing bool) {
	ctx := context.Background()
	smallID, nextID, reviewID := "T-6", "T-7", "T-8"
	if existing {
		smallID, nextID, reviewID = "T-8", "T-9", "T-7"
	}
	for _, id := range []string{smallID, nextID} {
		task, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: id})
		if err != nil || task.Status != graph.Pending || task.Attempt != 0 {
			t.Fatal(task, err)
		}
		inputCount(t, s.db, `SELECT COUNT(*) FROM tasks WHERE goal_id='G-2' AND id='`+id+`' AND execution_selected=1`, 1)
	}
	edges, err := s.Edges(ctx, "G-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []graph.Edge{
		{GoalID: "G-2", FromGoal: "G-1", From: "T-1", To: "T-5"},
		{GoalID: "G-2", FromGoal: "G-1", From: "T-2", To: smallID},
		{GoalID: "G-2", FromGoal: "G-2", From: smallID, To: nextID},
		{GoalID: "G-2", FromGoal: "G-2", From: smallID, To: "T-5"},
		{GoalID: "G-2", FromGoal: "G-2", From: nextID, To: "T-5"},
		{GoalID: "G-2", FromGoal: "G-2", From: "T-5", To: reviewID},
		{GoalID: "G-2", FromGoal: "G-2", From: smallID, To: reviewID},
		{GoalID: "G-2", FromGoal: "G-2", From: nextID, To: reviewID},
	} {
		found := false
		for _, got := range edges {
			found = found || got == edge
		}
		if !found {
			t.Fatal("missing edge", edge, edges)
		}
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: reviewID})
	if err != nil || !review.GoalReview || review.Status != graph.Pending || !graph.CoversPath(review.Touches, "core/a.go") {
		t.Fatal(review, err)
	}
}

func splitOtherState(t *testing.T, s *Store, existing bool) string {
	where := `goal_id='G-1'`
	if existing {
		where += ` OR (goal_id='G-2' AND id='T-6')`
	}
	var data string
	err := s.db.QueryRow(`SELECT json_array(
 (SELECT json_group_array(json_array(goal_id,id,status,attempt,execution_selected,command_generation,seq)) FROM (SELECT * FROM tasks WHERE ` + where + ` ORDER BY goal_id,id)),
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
		{name: "child with id", children: `[{"id":"T-8","title":"Again","spec":"same","touches":["core/"]}]`},
		{name: "out of range dep", children: `[{"title":"Again","spec":"replace","deps":["2"],"touches":["core/"]}]`},
		{name: "other failure decision", wrongSource: true},
		{name: "missing decision", missingDecision: true},
		{name: "local cycle", children: strings.Replace(splitChildren, `G-1/T-2`, `T-5`, 1)},
		{name: "cross Goal cycle", mutation: `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('G-1','G-2','T-5','T-2')`},
		{name: "done", mutation: `UPDATE tasks SET status='done',merged_commit='done' WHERE goal_id='G-2' AND id='T-5'`},
		{name: "review started", mutation: `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES('G-2','T-7',0,0,'goal_review','running','2026-01-01T00:00:00Z')`},
		{name: "Task definition", mutation: `UPDATE tasks SET spec='changed' WHERE goal_id='G-2' AND id='T-5'`},
		{name: "Goal definition", mutation: `UPDATE goals SET spec='changed' WHERE id='G-2'`},
		{name: "generation", mutation: `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='G-2' AND id='T-5'`},
		{name: "stop", mutation: `UPDATE tasks SET execution_selected=0 WHERE goal_id='G-2' AND id='T-5'`},
		{name: "compare", compare: true},
		{name: "other Goal addition", children: `[{"goal_id":"G-1","title":"bad","spec":"bad","touches":["core/"]}]`},
		{name: "self dep", children: `[{"title":"bad","spec":"bad","deps":["1"],"touches":["core/"]}]`},
		{name: "applied note error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF applied_decision ON attempt_advice BEGIN SELECT RAISE(ABORT,'note failed'); END`},
		{name: "selection error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF execution_selected ON tasks WHEN NEW.id='T-8' BEGIN SELECT RAISE(ABORT,'selection failed'); END`},
		{name: "generation error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'generation failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "refuse.sqlite3"), true)
			if row.compare {
				if _, err := s.db.Exec(`UPDATE tasks SET compare='fixed arm' WHERE goal_id='G-2' AND id='T-5'`); err != nil {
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

type splitSpecStep struct {
	integration string
	updatePatch string
	updateBy    string
	mutateSQL   string
	wantSpec    string
	noSpecEvent bool
}

type splitSpecCase struct {
	name        string
	initialSpec string
	steps       []splitSpecStep
}

func checkAttemptSplitSpecLayers(t *testing.T) {
	const base = "original outcome and completion tests"
	const i1, i2, i3 = "integrate layer one", "integrate layer two", "integrate layer three"
	rows := append(splitSpecOwnershipCases(base, i1, i2, i3), splitSpecFallbackCases(base, i1, i2)...)
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			runSplitSpecScenario(t, row.initialSpec, row.steps)
		})
	}
}

func splitSpecOwnershipCases(base, i1, i2, i3 string) []splitSpecCase {
	return []splitSpecCase{
		{name: "second split replaces first layer", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{integration: i2, wantSpec: base + "\n\n" + i2},
		}},
		{name: "repeated replacement keeps one layer", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{integration: i2, wantSpec: base + "\n\n" + i2},
			{integration: i3, wantSpec: base + "\n\n" + i3},
		}},
		{name: "same integration repeated then replaced", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{integration: i1, wantSpec: base + "\n\n" + i1, noSpecEvent: true},
			{integration: i3, wantSpec: base + "\n\n" + i3},
		}},
		{name: "same integration after replacement then replaced", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{integration: i2, wantSpec: base + "\n\n" + i2},
			{integration: i2, wantSpec: base + "\n\n" + i2, noSpecEvent: true},
			{integration: i3, wantSpec: base + "\n\n" + i3},
		}},
		{name: "human spec edit becomes new base", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"human edited spec"}]}`},
			{integration: i2, wantSpec: "human edited spec\n\n" + i2},
		}},
		{name: "human spec ending with prior integration is preserved", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"human base\n\n` + i1 + `"}]}`},
			{integration: i2, wantSpec: "human base\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "original ending with I1 strips only trailing layer", initialSpec: base + "\n\n" + i1, steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1 + "\n\n" + i1},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "original ending with I1 reverted by human appends", initialSpec: base + "\n\n" + i1, steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1 + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"` + base + `\n\n` + i1 + `"}]}`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "human revert to same spec value takes ownership", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"temporary spec"}]}`},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"` + base + `\n\n` + i1 + `"}]}`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "designer spec edit becomes new base", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","spec":"designer spec"}]}`, updateBy: "designer"},
			{integration: i2, wantSpec: "designer spec\n\n" + i2},
		}},
		{name: "non-spec updates keep engine ownership", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{updatePatch: `{"id":"G-2","update":[{"id":"T-5","title":"Renamed","brief":{"why":"w2","what":"x2","how":"h2"},"allowed":["core/","extra/"]}]}`},
			{integration: i2, wantSpec: base + "\n\n" + i2},
		}},
	}
}

func splitSpecFallbackCases(base, i1, i2 string) []splitSpecCase {
	return []splitSpecCase{
		{name: "non-JSON prior decision appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: `UPDATE decisions SET choice='not-json' WHERE id=(SELECT MAX(id) FROM decisions)`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "prior decision missing integration_spec appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: `UPDATE decisions SET choice='{"split":{}}' WHERE id=(SELECT MAX(id) FROM decisions)`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "missing spec event appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: `DELETE FROM events`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "mismatched tail appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: `UPDATE decisions SET choice='{"split":{"integration_spec":"other tail"}}' WHERE id=(SELECT MAX(id) FROM decisions)`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "changed spec mismatch appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: "UPDATE tasks SET spec='unrecorded spec\n\n" + i1 + "' WHERE goal_id='G-2' AND id='T-5'"},
			{integration: i2, wantSpec: "unrecorded spec\n\n" + i1 + "\n\n" + i2},
		}},
		{name: "non-split engine event appends", steps: []splitSpecStep{
			{integration: i1, wantSpec: base + "\n\n" + i1},
			{mutateSQL: `UPDATE attempt_advice SET applied_decision=NULL,applied_verdict='continue'`},
			{integration: i2, wantSpec: base + "\n\n" + i1 + "\n\n" + i2},
		}},
	}
}

func runSplitSpecScenario(t *testing.T, initialSpec string, steps []splitSpecStep) {
	s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "layers.sqlite3"), false)
	if initialSpec != "" {
		if _, err := s.db.Exec(`UPDATE tasks SET spec=? WHERE goal_id=? AND id=?`, initialSpec, ref.GoalID, ref.ID); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	var prevChild string
	splitIndex := 0
	for _, step := range steps {
		if step.updatePatch != "" {
			by := step.updateBy
			if by == "" {
				by = "human"
			}
			if _, err := s.UpdateGoal(ctx, []byte(step.updatePatch), by); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if step.mutateSQL != "" {
			if _, err := s.db.Exec(step.mutateSQL); err != nil {
				t.Fatal(err)
			}
			continue
		}
		splitIndex++
		prevChild = applySplitLayerStep(t, s, ref, prevChild, splitIndex, step)
	}
}

func applySplitLayerStep(t *testing.T, s *Store, ref graph.TaskRef, prevChild string, index int, step splitSpecStep) string {
	ctx := context.Background()
	if prevChild != "" {
		doneChild := graph.TaskRef{GoalID: ref.GoalID, ID: prevChild}
		moveTask(t, s, doneChild, graph.Event{Kind: graph.AttemptStarted})
		moveTask(t, s, doneChild, graph.Event{Kind: graph.AttemptMerged, Commit: fmt.Sprintf("commit-%d", index)})
		moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	}
	touch := fmt.Sprintf("core/part-%d.go", index)
	children := fmt.Sprintf(`[{"title":"Part %d","spec":"step work","touches":[%q]}]`, index, touch)
	source, decision := storedSplitChoiceSpec(t, s, ref, children, step.integration)
	eventsBefore := specChangeEventCount(t, s, ref)
	beforeTasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyAttemptSplit(ctx, ref, source, decision, designAt()); err != nil {
		t.Fatal(err)
	}
	got, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != graph.Pending || got.Spec != step.wantSpec {
		t.Fatalf("step %d: status=%s spec=%q; want pending %q", index, got.Status, got.Spec, step.wantSpec)
	}
	eventsAfter := specChangeEventCount(t, s, ref)
	if step.noSpecEvent && eventsAfter != eventsBefore {
		t.Fatalf("step %d: spec change events=%d; want unchanged %d", index, eventsAfter, eventsBefore)
	}
	if !step.noSpecEvent && eventsAfter != eventsBefore+1 {
		t.Fatalf("step %d: spec change events=%d; want %d", index, eventsAfter, eventsBefore+1)
	}
	childID := newlyAddedOrdinaryTask(t, s, ref.GoalID, beforeTasks)
	checkSplitStepGraph(t, s, childID, touch)
	return childID
}

func newlyAddedOrdinaryTask(t *testing.T, s *Store, goalID string, before []graph.Task) string {
	t.Helper()
	seen := make(map[string]bool, len(before))
	for _, task := range before {
		seen[task.ID] = true
	}
	after, err := s.Tasks(context.Background(), goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range after {
		if !seen[task.ID] && !task.GoalReview {
			return task.ID
		}
	}
	t.Fatalf("no newly added ordinary task in %+v", after)
	return ""
}

func checkSplitStepGraph(t *testing.T, s *Store, childID, touch string) {
	ctx := context.Background()
	child, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: childID})
	if err != nil || child.Status != graph.ReadyStatus || child.Attempt != 0 {
		t.Fatal(child, err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM tasks WHERE goal_id='G-2' AND id='`+childID+`' AND execution_selected=1`, 1)
	edges, err := s.Edges(ctx, "G-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []graph.Edge{
		{GoalID: "G-2", FromGoal: "G-2", From: childID, To: "T-5"},
		{GoalID: "G-2", FromGoal: "G-2", From: childID, To: "T-7"},
		{GoalID: "G-2", FromGoal: "G-2", From: "T-5", To: "T-7"},
	} {
		found := false
		for _, got := range edges {
			found = found || got == want
		}
		if !found {
			t.Fatalf("missing edge %+v in %+v", want, edges)
		}
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: "T-7"})
	if err != nil || !review.GoalReview || review.Status != graph.Pending || !graph.CoversPath(review.Touches, touch) {
		t.Fatal(review, err)
	}
}

func specChangeEventCount(t *testing.T, s *Store, ref graph.TaskRef) int {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN
  json_extract(e.payload,'$.operator_action.action')='update_goal'
  AND json_type(e.payload,'$.operator_action.before.task.spec')='text'
 END`, ref.GoalID, ref.ID).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
