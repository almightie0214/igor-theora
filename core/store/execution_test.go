package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func newExecutionStore(t *testing.T) (*Store, string) {
	path := executionProject(t)
	// Every fixture is a separate project under .theora, never the live DB.
	if output, err := exec.Command("git", "init", filepath.Dir(path)).CombinedOutput(); err != nil {
		t.Fatalf("temporary git init: %s: %v", output, err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.db.Exec("INSERT INTO run_control(id,mode,execution_contract) VALUES(1,'stopped',1)"); err != nil {
		t.Fatal(err)
	}
	return s, path
}

func addExecutionGoal(t *testing.T, s *Store, goal string, ids ...string) {
	var tasks []graph.Task
	var edges []graph.Edge
	for i, id := range ids {
		status := graph.ReadyStatus
		if i > 0 {
			status = graph.Pending
			edges = append(edges, graph.Edge{GoalID: goal, From: ids[i-1], To: id})
		}
		tasks = append(tasks, graph.Task{GoalID: goal, ID: id, Title: id, Spec: id, Status: status, Touches: []string{goal + "/" + id}})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: goal, Title: goal, Spec: goal}, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func executionCommand(t *testing.T, s *Store, generation int64, scope, action, target string) int64 {
	got, err := s.SelectExecution(context.Background(), ExecutionRequest{scope, action, target, generation})
	if err != nil || got != generation+1 {
		t.Fatalf("%s %s %s at %d: generation=%d, %v", scope, action, target, generation, got, err)
	}
	return got
}

func executionState(t *testing.T, s *Store, goal, id string) TaskExecution {
	state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func checkExecutionSelected(t *testing.T, s *Store, goal, id string, selected bool, generation int64) {
	state := executionState(t, s, goal, id)
	if state.Selected != selected || state.Generation != generation {
		t.Fatalf("%s/%s: %+v, want selected=%t generation=%d", goal, id, state, selected, generation)
	}
}

func TestExecutionSelection(t *testing.T) {
	t.Run("closure and task-only stop", testExecutionClosure)
	t.Run("snapshot excludes later registration", testExecutionSnapshot)
	t.Run("concurrent registration", testExecutionRegistration)
	t.Run("project restart and role isolation", testExecutionRestart)
	t.Run("late provider result", testExecutionLateResult)
}

func testExecutionClosure(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b", "c")
	addExecutionGoal(t, s, "other", "independent")
	generation := executionCommand(t, s, 0, "task", "start", "g/c")
	for _, id := range []string{"a", "b", "c"} {
		checkExecutionSelected(t, s, "g", id, true, generation)
	}
	checkExecutionSelected(t, s, "g", "goal-review", false, 0)
	checkExecutionSelected(t, s, "other", "independent", false, 0)
	generation = executionCommand(t, s, generation, "task", "stop", "g/c")
	checkExecutionSelected(t, s, "g", "a", true, 1)
	checkExecutionSelected(t, s, "g", "b", true, 1)
	checkExecutionSelected(t, s, "g", "c", false, generation)
	// A shared prerequisite is not reselected merely because a selected
	// dependent waits for it. Its status stays ready rather than paused.
	generation = executionCommand(t, s, generation, "task", "start", "g/c")
	generation = executionCommand(t, s, generation, "task", "stop", "g/a")
	checkExecutionSelected(t, s, "g", "c", true, generation-1)
	tasks, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	refs := graph.ExecutionCandidates(tasks, []graph.Edge{{GoalID: "g", From: "a", To: "b"}, {GoalID: "g", From: "b", To: "c"}}, []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "g", ID: "c"}})
	if len(refs) != 0 {
		t.Fatalf("dependent started without prerequisite: %+v", refs)
	}
	for _, task := range tasks {
		if task.Attempt != 0 || task.Status == graph.Running || task.Status == graph.Paused {
			t.Fatalf("selection changed lifecycle: %+v", task)
		}
	}
	// Cross-Goal edges include only their unfinished closure, not a Goal group.
	if _, err := s.db.Exec("INSERT INTO task_edges VALUES('g','other','independent','a')"); err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "goal", "start", "g")
	checkExecutionSelected(t, s, "other", "independent", true, generation)
	generation = executionCommand(t, s, generation, "goal", "stop", "g")
	checkExecutionSelected(t, s, "other", "independent", true, generation-1)
}

func testExecutionSnapshot(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b")
	generation := executionCommand(t, s, 0, "project", "start", "")
	// UpdateGoal extends goal-review's prerequisites after the start snapshot.
	data := []byte(`{"id":"g","title":"g","spec":"g","tasks":[
		{"id":"a","title":"a","spec":"a","touches":["g/a"]},
		{"id":"b","title":"b","spec":"b","touches":["g/b"],"deps":["a"]},
		{"id":"new","title":"new","spec":"new","touches":["g/new"]},
		{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["g/a","g/b"],"deps":["a","b"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	addExecutionGoal(t, s, "later", "a")
	checkExecutionSelected(t, s, "g", "goal-review", true, generation)
	checkExecutionSelected(t, s, "g", "new", false, 0)
	checkExecutionSelected(t, s, "later", "a", false, 0)
	if state := executionState(t, s, "later", "a"); state.FirstRequestOrder != 0 {
		t.Fatalf("registration assigned request order: %+v", state)
	}
	// Retransmission must not recompute a larger snapshot with new work.
	got, err := s.SelectExecution(ctx, ExecutionRequest{"project", "start", "", 0})
	if !errors.Is(err, ErrExecutionGeneration) || got != generation {
		t.Fatalf("stale snapshot request: %d %v", got, err)
	}
	checkExecutionSelected(t, s, "g", "new", false, 0)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, "g", "new", true, generation)
	checkExecutionSelected(t, s, "later", "a", true, generation)
}

func testExecutionRegistration(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	addExecutionGoal(t, s, "existing", "a")
	for i := range 8 {
		goal := fmt.Sprintf("new-%d", i)
		begin := make(chan struct{})
		registered := make(chan error, 1)
		go func() {
			<-begin
			registered <- other.AddGoal(context.Background(), graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus}}, nil)
		}()
		close(begin)
		generation := executionCommand(t, s, int64(i), "project", "start", "")
		if err := <-registered; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "a")
		if state.Selected {
			if state.Generation != generation || state.FirstRequestOrder == 0 {
				t.Fatalf("partial snapshot: %+v", state)
			}
		} else if state.Generation != 0 || state.FirstRequestOrder != 0 {
			t.Fatalf("registration changed execution: %+v", state)
		}
		checkExecutionSelected(t, s, "existing", "a", true, generation)
	}
}

func testExecutionRestart(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a", "b", "c")
	addExecutionGoal(t, s, "compare", "arm")
	for _, query := range []string{
		`UPDATE tasks SET compare='{"pair":1}',execution_selected=1,command_generation=19 WHERE goal_id='compare'`,
		`UPDATE tasks SET status='ready',blocked_reason=NULL,execution_selected=1,command_generation=20 WHERE goal_id IN ` + reservedGoals,
		`UPDATE tasks SET status='blocked',blocked_reason='needs_input: explain' WHERE goal_id='g' AND id='b'`,
		`UPDATE tasks SET status='done',merged_commit='published' WHERE goal_id='g' AND id='a'`,
		`UPDATE tasks SET status='blocked',blocked_reason='closed: withdrawn' WHERE goal_id='g' AND id='goal-review'`,
		`UPDATE tasks SET status='paused',attempt=2 WHERE goal_id='g' AND id='c'`,
		`UPDATE run_control SET auto_start=1`,
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	generation := executionCommand(t, s, 0, "project", "start", "")
	checkExecutionSelected(t, s, "g", "a", false, 0)
	checkExecutionSelected(t, s, "g", "goal-review", false, 0)
	checkExecutionSelected(t, s, "g", "b", true, generation)
	checkExecutionSelected(t, s, "g", "c", true, generation)
	generation = executionCommand(t, s, generation, "task", "stop", "g/c")
	checkExecutionSelected(t, s, "g", "c", false, generation)
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, "g", "c", true, generation)
	generation = executionCommand(t, s, generation, "project", "stop", "")
	for _, id := range []string{"b", "c"} {
		checkExecutionSelected(t, s, "g", id, false, generation)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.AutoStart || control.Generation != generation {
		t.Fatalf("project stop: %+v %v", control, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("selection overwrote lifecycle: %+v %v", after, err)
	}
	checkExecutionSelected(t, s, "compare", "arm", true, 19)
	for _, ref := range []graph.TaskRef{{GoalID: BriefGoal, ID: BriefTask}, {GoalID: DesignGoal, ID: DesignTask}, {GoalID: RetroGoal, ID: RetroTask}} {
		checkExecutionSelected(t, s, ref.GoalID, ref.ID, true, 20)
	}
	for _, target := range []string{"compare/arm", DesignGoal + "/" + DesignTask} {
		if _, err := s.SelectExecution(ctx, ExecutionRequest{"task", "stop", target, generation}); !errors.Is(err, graph.ErrExecutionTargetUnknown) {
			t.Fatalf("explicit excluded target %s: %v", target, err)
		}
	}
}

// Scripted provider output arrives only after stop and start have committed.
// No provider, network, credentials or engine activation is involved.
type executionProvider struct{ response string }

func (p executionProvider) finish(ctx context.Context, s *Store, run int64, at time.Time) error {
	if err := s.AppendEvent(ctx, run, "model_response", p.response, at); err != nil {
		return err
	}
	return s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", Usage{}, at)
}

func testExecutionLateResult(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	generation := executionCommand(t, s, 0, "task", "start", "g/a")
	if _, err := s.db.Exec("UPDATE tasks SET status='running',attempt=2 WHERE goal_id='g'"); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 2, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "task", "stop", "g/a")
	checkExecutionSelected(t, s, "g", "a", false, generation)
	generation = executionCommand(t, s, generation, "task", "start", "g/a")
	checkExecutionSelected(t, s, "g", "a", true, generation)
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 2 {
		t.Fatalf("start while stopping dispatched: %+v %v", task, err)
	}
	provider := executionProvider{`{"Provider":"fake","Model":"scripted"}`}
	if err := provider.finish(ctx, s, run, at); err != nil {
		t.Fatal(err)
	}
	recordExecutionStop(t, s, task, at)
	state := executionState(t, s, "g", "a")
	if !state.Selected || state.Generation != generation {
		t.Fatalf("late result overwrote newer request: %+v", state)
	}
	task, err = s.Task(ctx, ref)
	if err != nil || task.Status != graph.Paused || task.Attempt != 2 {
		t.Fatalf("late cleanup: %+v %v", task, err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("selection created attempts or runs: %+v %v", runs, err)
	}
}

func recordExecutionStop(t *testing.T, s *Store, task graph.Task, at time.Time) {
	tr, err := graph.Next(task, graph.Event{Kind: graph.UserStopped})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(context.Background(), graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, tr, at); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionRequestOrder(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		addExecutionGoal(t, s, fmt.Sprintf("g%d", i), "a", "b")
	}
	generation := executionCommand(t, s, 0, "task", "start", "g5/a")
	request := ExecutionRequest{"task", "start", "g5/a", 0}
	got, err := s.SelectExecution(ctx, request)
	if !errors.Is(err, ErrExecutionGeneration) || got != generation {
		t.Fatalf("duplicate: %d %v", got, err)
	}
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionOrders(t, s, []string{"g5", "g1", "g2", "g3", "g4"})
	generation = executionCommand(t, s, generation, "goal", "stop", "g5")
	checkExecutionSelected(t, s, "g1", "a", true, 2)
	generation = executionCommand(t, s, generation, "goal", "start", "g5")
	checkExecutionOrders(t, s, []string{"g5", "g1", "g2", "g3", "g4"})
	// Same-goal later tasks inherit the first request even if not originally
	// selected; another project start cannot renumber that Goal.
	checkExecutionSelected(t, s, "g5", "b", true, generation)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	checkExecutionOrders(t, other, []string{"g5", "g1", "g2", "g3", "g4"})
	for _, db := range []*Store{s, other} {
		checkExecutionSelected(t, db, "g5", "a", true, generation)
	}
	t.Run("simultaneous first requests", testExecutionConcurrentOrder)
}

func checkExecutionOrders(t *testing.T, s *Store, goals []string) {
	for i, goal := range goals {
		if state := executionState(t, s, goal, "a"); state.FirstRequestOrder != int64(i+1) {
			t.Fatalf("%s: first order=%d, want %d", goal, state.FirstRequestOrder, i+1)
		}
	}
}

func testExecutionConcurrentOrder(t *testing.T) {
	s, path := newExecutionStore(t)
	addExecutionGoal(t, s, "first", "a")
	addExecutionGoal(t, s, "second", "a")
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	begin := make(chan struct{})
	type answer struct {
		goal       string
		generation int64
		err        error
	}
	results := make(chan answer, 2)
	for i, db := range []*Store{s, other} {
		goal := []string{"first", "second"}[i]
		go func() {
			<-begin
			generation, err := db.SelectExecution(context.Background(), ExecutionRequest{"goal", "start", goal, 0})
			results <- answer{goal, generation, err}
		}()
	}
	close(begin)
	var winner, loser string
	for range 2 {
		result := <-results
		if result.generation != 1 {
			t.Fatalf("concurrent generation: %+v", result)
		}
		if result.err == nil {
			winner = result.goal
		} else if errors.Is(result.err, ErrExecutionGeneration) {
			loser = result.goal
		} else {
			t.Fatal(result.err)
		}
	}
	if winner == "" || loser == "" {
		t.Fatalf("expected one CAS winner: %q, %q", winner, loser)
	}
	checkExecutionSelected(t, s, winner, "a", true, 1)
	checkExecutionSelected(t, s, loser, "a", false, 0)
	executionCommand(t, other, 1, "goal", "start", loser)
	checkExecutionOrders(t, s, []string{winner, loser})
	executionCommand(t, s, 2, "project", "start", "")
	checkExecutionOrders(t, other, []string{winner, loser})
}

func TestExecutionSelectionErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	for _, request := range []ExecutionRequest{
		{"project", "auto", "", 0}, {"project", "start", "", -1},
		{"project", "start", "g", 0}, {"task", "start", "g/nope", 0},
	} {
		if _, err := s.SelectExecution(ctx, request); err == nil {
			t.Fatalf("accepted %+v", request)
		}
	}
	for _, query := range []string{
		"UPDATE run_control SET execution_contract=0",
		"DELETE FROM run_control",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SelectExecution(ctx, ExecutionRequest{"project", "start", "", 0}); !errors.Is(err, ErrExecutionContractInactive) {
			t.Fatalf("contract zero allowed: %v", err)
		}
		checkExecutionSelected(t, s, "g", "a", false, 0)
	}
	if _, err := s.db.Exec("INSERT INTO run_control(id,mode,execution_contract) VALUES(1,'until',1)"); err != nil {
		t.Fatal(err)
	}
	// Failure after assigning first order and task selection rolls everything back.
	if _, err := s.db.Exec(`CREATE TRIGGER reject_selection BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'selection rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectExecution(ctx, ExecutionRequest{"project", "start", "", 0}); err == nil {
		t.Fatal("expected trigger failure")
	}
	checkExecutionSelected(t, s, "g", "a", false, 0)
	if state := executionState(t, s, "g", "a"); state.FirstRequestOrder != 0 {
		t.Fatalf("failed transaction assigned order: %+v", state)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_selection"); err != nil {
		t.Fatal(err)
	}
}

// Keep raw SQL observations under .theora as well as in verbose test output.
func executionObservation(t *testing.T, s *Store, label string) {
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query(`SELECT goal_id,tasks.id,execution_selected,tasks.command_generation,first_request_order,stopped,status
		FROM tasks JOIN goals ON goals.id=tasks.goal_id ORDER BY tasks.seq`)
	if err != nil {
		t.Fatal(err)
	}
	text := fmt.Sprintf("%s %s control=%+v\n", t.Name(), label, control)
	for rows.Next() {
		var goal, id, status string
		var selected, generation, order, stopped int64
		if err := rows.Scan(&goal, &id, &selected, &generation, &order, &stopped, &status); err != nil {
			t.Fatal(err)
		}
		text += fmt.Sprintf("%s/%s selected=%d generation=%d order=%d stopped=%d status=%s\n", goal, id, selected, generation, order, stopped, status)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(filepath.Dir(wd)), ".theora", strings.ReplaceAll(t.Name(), "/", "-")+"-"+label+".txt")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	t.Log(text)
}

func autoStartCommand(t *testing.T, s *Store, enabled bool, generation int64) int64 {
	got, err := s.SetExecutionAutoStart(context.Background(), enabled, generation)
	if err != nil || got != generation+1 {
		t.Fatalf("auto=%t at %d: %d %v", enabled, generation, got, err)
	}
	return got
}

func TestExecutionAutoStart(t *testing.T) {
	t.Run("switches and internal registration", testExecutionAutoSwitches)
	t.Run("stopped Goal and prerequisite", testExecutionAutoUpdate)
	t.Run("project stop concurrent registration", testExecutionAutoStop)
	t.Run("project stop concurrent update", testExecutionAutoUpdateRace)
	t.Run("errors roll back", testExecutionAutoErrors)
}

func testExecutionAutoSwitches(t *testing.T) {
	s, _ := newExecutionStore(t)
	addExecutionGoal(t, s, "before", "a")
	generation := autoStartCommand(t, s, true, 0)
	checkExecutionSelected(t, s, "before", "a", false, 0)
	addExecutionGoal(t, s, "after", "a", "b")
	for _, id := range []string{"a", "b", "goal-review"} {
		checkExecutionSelected(t, s, "after", id, true, generation)
	}
	checkExecutionOrders(t, s, []string{"after"})
	addExecutionGoal(t, s, "theora-synthetic", "a")
	checkExecutionSelected(t, s, "theora-synthetic", "a", false, 0)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "comparison"}, []graph.Task{{GoalID: "comparison", ID: "arm", Status: graph.ReadyStatus, Compare: `{"pair":1}`}}, nil); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "comparison", "arm", false, 0)
	generation = autoStartCommand(t, s, false, generation)
	checkExecutionSelected(t, s, "after", "a", true, 1)
	addExecutionGoal(t, s, "off", "a")
	checkExecutionSelected(t, s, "off", "a", false, 0)
	generation = autoStartCommand(t, s, true, generation)
	checkExecutionSelected(t, s, "off", "a", false, 0)
	addExecutionGoal(t, s, "again", "a")
	checkExecutionSelected(t, s, "again", "a", true, generation)
	checkExecutionOrders(t, s, []string{"after", "again"})
	executionObservation(t, s, "switches")
}

func testExecutionAutoUpdate(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	addExecutionGoal(t, s, "other", "a")
	generation := executionCommand(t, s, 0, "goal", "start", "other")
	generation = executionCommand(t, s, generation, "goal", "start", "g")
	generation = executionCommand(t, s, generation, "goal", "stop", "g")
	// An old Goal stop marker must not become a future-registration veto.
	if _, err := s.SetGoalStopped(ctx, "g", true); err != nil {
		t.Fatal(err)
	}
	generation = autoStartCommand(t, s, true, generation)
	data := []byte(`{"id":"g","title":"g","spec":"g","tasks":[
		{"id":"a","title":"a","spec":"a","touches":["g/a"]},
		{"id":"b","title":"b","spec":"b","touches":["g/b"],"deps":["a"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "maestro"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "g", "a", false, 3)
	checkExecutionSelected(t, s, "g", "b", true, generation)
	checkExecutionSelected(t, s, "g", "goal-review", true, generation)
	checkExecutionSelected(t, s, "other", "a", true, 1)
	checkExecutionOrders(t, s, []string{"other", "g"})
	tasks, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	candidates := graph.ExecutionCandidates(tasks, edges, []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "g", ID: "goal-review"}})
	if len(candidates) != 0 {
		t.Fatalf("auto start woke a stopped prerequisite: %+v", candidates)
	}
	generation = executionCommand(t, s, generation, "task", "stop", "g/goal-review")
	data = []byte(strings.TrimSuffix(string(data), `]}`) + `,{"id":"c","title":"c","spec":"c","touches":["g/c"]},{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["g/a","g/b"],"deps":["a","b"]}]}`)
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, "g", "c", true, generation)
	checkExecutionSelected(t, s, "g", "goal-review", false, generation)
	checkExecutionSelected(t, s, "g", "b", true, generation-1)
	executionObservation(t, s, "update")
}

func testExecutionAutoStop(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	generation := int64(0)
	for i := range 12 {
		generation = autoStartCommand(t, s, true, generation)
		goal := fmt.Sprintf("race-%d", i)
		begin := make(chan struct{})
		registered := make(chan error, 1)
		go func() {
			<-begin
			registered <- other.AddGoal(ctx, graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus}}, nil)
		}()
		close(begin)
		generation = executionCommand(t, s, generation, "project", "stop", "")
		if err := <-registered; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "a")
		if state.Selected || (state.Generation != 0 && state.Generation != generation) {
			t.Fatalf("nonserial stop/registration: %+v", state)
		}
		control, err := other.ExecutionControl(ctx)
		if err != nil || control.AutoStart || control.Generation != generation {
			t.Fatalf("auto stop: %+v %v", control, err)
		}
		addExecutionGoal(t, other, fmt.Sprintf("later-%d", i), "a")
		checkExecutionSelected(t, s, fmt.Sprintf("later-%d", i), "a", false, 0)
	}
	generation = executionCommand(t, s, generation, "project", "start", "")
	addExecutionGoal(t, other, "after-start", "a")
	checkExecutionSelected(t, s, "after-start", "a", false, 0)
	checkExecutionSelected(t, s, "race-0", "a", true, generation)
	executionObservation(t, other, "serialized")
}

func testExecutionAutoUpdateRace(t *testing.T) {
	s, path := newExecutionStore(t)
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	generation := int64(0)
	for i := range 12 {
		goal := fmt.Sprintf("update-%d", i)
		addExecutionGoal(t, s, goal, "a")
		generation = autoStartCommand(t, s, true, generation)
		data := []byte(fmt.Sprintf(`{"id":%q,"title":%q,"spec":%q,"tasks":[
			{"id":"a","title":"a","spec":"a","touches":[%q]},
			{"id":"b","title":"b","spec":"b","touches":[%q]}]}`, goal, goal, goal, goal+"/a", goal+"/b"))
		begin := make(chan struct{})
		updated := make(chan error, 1)
		go func() {
			<-begin
			_, err := other.UpdateGoal(ctx, data, "maestro")
			updated <- err
		}()
		close(begin)
		generation = executionCommand(t, s, generation, "project", "stop", "")
		if err := <-updated; err != nil {
			t.Fatal(err)
		}
		state := executionState(t, s, goal, "b")
		if state.Selected || (state.Generation != 0 && state.Generation != generation) || (state.FirstRequestOrder != 0) != (state.Generation != 0) {
			t.Fatalf("nonserial stop/update: %+v", state)
		}
		checkExecutionSelected(t, s, goal, "goal-review", false, state.Generation)
		checkExecutionSelected(t, s, goal, "a", false, generation)
	}
	executionObservation(t, other, "serialized-update")
}

func testExecutionAutoErrors(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, -1); err == nil {
		t.Fatal("accepted negative generation")
	}
	autoStartCommand(t, s, true, 0)
	if got, err := s.SetExecutionAutoStart(ctx, false, 0); got != 1 || !errors.Is(err, ErrExecutionGeneration) {
		t.Fatal(got, err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_order BEFORE UPDATE OF first_request_order ON goals BEGIN SELECT RAISE(ABORT,'order rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "failed"}, []graph.Task{{GoalID: "failed", ID: "a", Status: graph.ReadyStatus}}, nil); err == nil {
		t.Fatal("registration ignored selection error")
	}
	if _, err := s.Goal(ctx, "failed"); !errors.Is(err, ErrGoalNotFound) {
		t.Fatal("partial registration", err)
	}
	if _, err := s.db.Exec("UPDATE run_control SET execution_contract=0,auto_start=0,command_generation=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetExecutionAutoStart(ctx, true, 0); !errors.Is(err, ErrExecutionContractInactive) {
		t.Fatal(err)
	}
	addExecutionGoal(t, s, "contract-zero", "a")
	checkExecutionSelected(t, s, "contract-zero", "a", false, 0)
	executionObservation(t, s, "inactive")
}

func TestCompareControlIsolation(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	generation := autoStartCommand(t, s, true, 0)
	const goal = "theora-compare-new"
	tasks := []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus, Compare: `{"pair":1,"arm":"a"}`}, {GoalID: goal, ID: "b", Status: graph.ReadyStatus, Compare: `{"pair":1,"arm":"b"}`}}
	if err := s.AddGoal(ctx, graph.Goal{ID: goal}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	g, err := s.Goal(ctx, goal)
	if err != nil || !g.Stopped {
		t.Fatalf("new comparison has no explicit start: %+v %v", g, err)
	}
	for _, id := range []string{"a", "b"} {
		checkExecutionSelected(t, s, goal, id, false, 0)
	}
	generation = executionCommand(t, s, generation, "project", "start", "")
	checkExecutionSelected(t, s, goal, "a", false, 0)
	if changed, err := s.SetGoalStopped(ctx, goal, false); err != nil || !changed {
		t.Fatal("existing comparison start", changed, err)
	}
	generation++
	for _, id := range []string{"a", "b"} {
		checkExecutionSelected(t, s, goal, id, true, generation)
		if state := executionState(t, s, goal, id); state.FirstRequestOrder != 0 {
			t.Fatal("comparison got project order", state)
		}
	}
	if changed, err := s.SetGoalStopped(ctx, goal, false); err != nil || changed {
		t.Fatal("duplicate comparison start", changed, err)
	}
	testCompareStop(t, s, goal, generation)
}

func testCompareStop(t *testing.T, s *Store, goal string, generation int64) {
	ctx := context.Background()
	at := time.Date(2026, 10, 15, 1, 0, 0, 0, time.UTC)
	ref := graph.TaskRef{GoalID: goal, ID: "a"}
	if err := s.ApplyTransition(ctx, ref, graph.Transition{From: graph.ReadyStatus, To: graph.Running, Attempt: 1}, at); err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, Run{GoalID: goal, TaskID: "a", Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	generation = executionCommand(t, s, generation, "project", "stop", "")
	checkExecutionSelected(t, s, goal, "a", true, generation-1)
	if _, err := s.SetGoalStopped(ctx, goal, true); err != nil {
		t.Fatal(err)
	}
	generation++
	for _, id := range []string{"a", "b"} {
		checkExecutionSelected(t, s, goal, id, false, generation)
	}
	task, err := s.Task(ctx, ref)
	runs, runErr := s.Runs(ctx, ref, nil)
	if err != nil || runErr != nil || task.Status != graph.Running || len(runs) != 1 || runs[0].Status != "running" {
		t.Fatalf("comparison stop cut off in-flight work: %+v %+v %v %v", task, runs, err, runErr)
	}
	if err := (executionProvider{`{"Provider":"fake","Model":"scripted"}`}).finish(ctx, s, run, at); err != nil {
		t.Fatal(err)
	}
	checkExecutionSelected(t, s, goal, "a", false, generation)
	executionObservation(t, s, "comparison")
}

func TestExecutionSequenceLimits(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "g", "a")
	for _, column := range []string{"run_control.command_generation", "goals.first_request_order"} {
		if column == "run_control.command_generation" {
			if _, err := s.db.Exec("UPDATE run_control SET command_generation=?", int64(math.MaxInt64)); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := s.db.Exec("UPDATE run_control SET command_generation=0; UPDATE goals SET first_request_order=9223372036854775807 WHERE id='g'"); err != nil {
				t.Fatal(err)
			}
			addExecutionGoal(t, s, "new", "a")
		}
		expected := int64(0)
		if column == "run_control.command_generation" {
			expected = math.MaxInt64
		}
		if _, err := s.SelectExecution(ctx, ExecutionRequest{"project", "start", "", expected}); !errors.Is(err, ErrExecutionSequenceFull) {
			t.Fatalf("%s overflow: %v", column, err)
		}
		checkExecutionSelected(t, s, "g", "a", false, 0)
	}
}
