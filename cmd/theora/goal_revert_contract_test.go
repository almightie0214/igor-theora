package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type revertRequestRepo struct {
	from    map[string]string
	files   map[string][]string
	rank    map[string]int
	failure string
}

func (r *revertRequestRepo) RevertCommit(_ context.Context, from, to, message string) (string, error) {
	if r.failure == "revert" {
		return "", errors.New("revert Git failed")
	}
	if r.from[to] != from || !strings.HasPrefix(message, "Revert G-1/") {
		return "", fmt.Errorf("unexpected range %s..%s: %s", from, to, message)
	}
	return "reverse-" + to, nil
}

func (r *revertRequestRepo) ChangedFiles(_ context.Context, from, to string) ([]string, error) {
	if r.failure == "files" {
		return nil, errors.New("files Git failed")
	}
	if to != "reverse-"+from {
		return nil, errors.New("ChangedFiles did not compare N to R")
	}
	return r.files[from], nil
}

func (r *revertRequestRepo) IsAncestor(_ context.Context, from, to string) (bool, error) {
	if r.failure == "ancestor" {
		return false, errors.New("ancestor Git failed")
	}
	if r.failure == "unrelated" {
		return false, nil
	}
	a, aOK := r.rank[from]
	b, bOK := r.rank[to]
	if !aOK || !bOK {
		return false, errors.New("unknown ancestry input")
	}
	return a <= b, nil
}

type revertRequestFixture struct {
	project string
	s       *store.Store
	db      *sql.DB
	repo    *revertRequestRepo
}

func revertHash(n int) string { return strings.Repeat(fmt.Sprint(n), 40) }

func newRevertRequest(t *testing.T, review bool) revertRequestFixture {
	project, s := executionTestProject(t)
	f := revertRequestFixture{project: project, s: s, db: compareDB(t, project), repo: &revertRequestRepo{
		from: map[string]string{}, files: map[string][]string{}, rank: map[string]int{},
	}}
	tasks := []graph.Task{}
	for i, name := range []string{"older", "newer", "unchanged", "protected"} {
		tasks = append(tasks, graph.Task{ID: fmt.Sprint(i + 1), Title: "User task " + name, Spec: "User specification", Status: graph.ReadyStatus, Touches: []string{"core/"}, Allowed: []string{"core/"}})
	}
	_, _, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "User Goal", Spec: "User Goal specification", Design: "Original design"}, tasks, nil)
	designOK(t, err)
	compareSQL(t, f.db, "UPDATE tasks SET status='done',merged_commit=? WHERE goal_id='G-1'", revertHash(4))
	// The earlier run belongs to the later landing, not the earlier landing.
	f.landing(t, "T-2", 1, 2)
	f.landing(t, "T-1", 0, 1)
	f.landing(t, "T-3", 3, 3)
	f.landing(t, "T-4", 3, 4)
	f.repo.files[revertHash(1)] = []string{"core/first.go"}
	for i := range 60 {
		f.repo.files[revertHash(2)] = append(f.repo.files[revertHash(2)], fmt.Sprintf("core/second/file%d.go", i))
	}
	if review {
		f.landing(t, "T-5", 4, 5)
		f.repo.files[revertHash(5)] = []string{"core/review.go"}
	}
	return f
}

func (f revertRequestFixture) landing(t *testing.T, task string, from, to int) {
	ctx := context.Background()
	id, err := f.s.StartRun(ctx, store.Run{GoalID: "G-1", TaskID: task, Attempt: 1, Round: 1, Stage: "merge", StartedAt: compareAt(1)})
	designOK(t, err)
	result, err := json.Marshal(map[string]string{"expected_old": revertHash(from), "new": revertHash(to)})
	designOK(t, err)
	designOK(t, f.s.FinishRun(ctx, id, "succeeded", "", string(result), compareAt(2)))
	compareSQL(t, f.db, "UPDATE tasks SET merged_commit=? WHERE goal_id='G-1' AND id=?", revertHash(to), task)
	f.repo.from[revertHash(to)] = revertHash(from)
	f.repo.rank[revertHash(to)] = to
}

func (f revertRequestFixture) actions() goalRevertActions {
	return goalRevertActions{
		open: func(context.Context, string) (revertRepository, error) {
			if f.repo.failure == "open" {
				return nil, errors.New("open Git failed")
			}
			return f.repo, nil
		},
	}
}

func (f revertRequestFixture) dependent(t *testing.T, title, status string) graph.Goal {
	ctx := context.Background()
	goal, _, err := f.s.RegisterGoal(ctx, graph.Goal{Title: title, Spec: "spec"}, []graph.Task{{ID: "1", Title: "one", Spec: "spec", Touches: []string{"dep.txt"}, Status: graph.Pending}}, []graph.Edge{{FromGoal: "G-1", From: "T-1", To: "1"}})
	designOK(t, err)
	if status == "done" {
		compareSQL(t, f.db, "UPDATE tasks SET status='done',merged_commit=? WHERE goal_id=?", revertHash(6), goal.ID)
	}
	if status == "closed" {
		_, err := f.s.CloseGoal(ctx, goal.ID, "withdrawn", "human")
		designOK(t, err)
	}
	stored, err := f.s.Goal(ctx, goal.ID)
	designOK(t, err)
	return stored
}

func caseGoalRevertRequests(t *testing.T) {
	t.Run("registration", caseGoalRevertRegistration)
	t.Run("closed", caseGoalRevertClosed)
	t.Run("rejections", caseGoalRevertRejections)
	t.Run("routing", caseGoalRevertRouting)
	t.Run("start failure", caseGoalRevertStartFailure)
	t.Run("dependent reads", caseGoalRevertDependentReads)
}

func caseGoalRevertDependentReads(t *testing.T) {
	testHome(t)
	var want map[string]int64
	for _, n := range []int{1, 10} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newListReadFixture(t)
			ctx := t.Context()
			_, _, err := f.s.RegisterGoal(ctx, graph.Goal{Title: "target", Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Touches: []string{"a.txt"}, Status: graph.ReadyStatus}}, nil)
			designOK(t, err)
			var labels []string
			for i := range n {
				goal, tasks, err := f.s.RegisterGoal(ctx, graph.Goal{Title: fmt.Sprintf("dep-%02d", i), Spec: "s"}, []graph.Task{{ID: "1", Title: "t", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, []graph.Edge{{FromGoal: "G-1", From: "T-1", To: "1"}})
				designOK(t, err)
				finishWaitsTask(t, f.s, graph.TaskRef{GoalID: goal.ID, ID: tasks[0].ID})
				labels = append(labels, goalNumbers(f.project).Label(goal.Seq))
			}
			withdrawn, _, err := f.s.RegisterGoal(ctx, graph.Goal{Title: "withdrawn", Spec: "s"}, []graph.Task{{ID: "1", Title: "t", Spec: "s", Touches: []string{"t.txt"}, Status: graph.Pending}}, []graph.Edge{{FromGoal: "G-1", From: "T-1", To: "1"}})
			designOK(t, err)
			_, err = f.s.CloseGoal(ctx, withdrawn.ID, "closed", "human")
			designOK(t, err)
			f.install(t)
			got, err := revertDependents(ctx, f.s, f.project, "G-1")
			designOK(t, err)
			compareEqual(t, got, labels)
			reads := f.counts()
			compareEqual(t, reads["runs"], int64(0))
			for _, table := range []string{"goals", "tasks", "task_edges"} {
				compareEqual(t, reads[table], int64(1))
			}
			if want == nil {
				want = reads
			} else {
				compareEqual(t, reads, want)
			}
		})
	}
}

func caseGoalRevertRegistration(t *testing.T) {
	for _, mode := range []string{"cli", "console"} {
		t.Run(mode, func(t *testing.T) {
			testHome(t)
			f := newRevertRequest(t, mode == "console")
			home, err := os.UserHomeDir()
			designOK(t, err)
			designOK(t, lang.Save(home, "en"))
			done := f.dependent(t, "finished", "done")
			f.dependent(t, "withdrawn", "closed")
			wake := readyConsoleExecution(t, f.project)
			ctx := contractContext(t)
			original, err := f.s.Tasks(ctx, "G-1")
			designOK(t, err)
			target, err := f.s.Goal(ctx, "G-1")
			designOK(t, err)
			arg := "G-1"
			if mode == "console" {
				arg = "g-1"
			}
			t.Setenv("PATH", t.TempDir())
			var out bytes.Buffer
			code, err := sendRevertRequest(t, f, mode, arg, &out)
			if code != 0 || err != nil {
				t.Fatalf("request: %d %v output=%s", code, err, &out)
			}
			awaitSignal(t, wake)
			id, found, err := f.s.RevertGoal(ctx, "G-1")
			designOK(t, err)
			if !found {
				t.Fatal("revert goal not recorded")
			}
			checkRevertRegistration(t, f, id, target, done, mode == "console", out.String())
			after, err := f.s.Tasks(ctx, "G-1")
			designOK(t, err)
			compareEqual(t, after, original)
			afterGoal, err := f.s.Goal(ctx, "G-1")
			designOK(t, err)
			compareEqual(t, afterGoal, target)
			before := projectDBImage(t, f.project)
			out.Reset()
			code, err = sendRevertRequest(t, f, mode, "G-1", &out)
			var exists *goalExistsError
			if code != 2 || !errors.As(err, &exists) || exists.id != id || out.Len() != 0 || projectDBImage(t, f.project) != before {
				t.Fatal("duplicate changed state", code, err, &out)
			}
		})
	}
}

func caseGoalRevertClosed(t *testing.T) {
	testHome(t)
	f := newRevertRequest(t, false)
	closeRevertTarget(t, f)
	wake := readyConsoleExecution(t, f.project)
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	code, err := sendRevertRequest(t, f, "cli", "G-1", &out)
	if code != 0 || err != nil {
		t.Fatalf("revert closed Goal: %d %v output=%s", code, err, &out)
	}
	awaitSignal(t, wake)
	ctx := t.Context()
	id, found, err := f.s.RevertGoal(ctx, "G-1")
	designOK(t, err)
	if !found {
		t.Fatal("revert goal not recorded")
	}
	tasks, err := f.s.Tasks(ctx, id)
	designOK(t, err)
	counts := map[string]int{}
	for _, task := range tasks {
		counts[task.Reverts]++
	}
	compareEqual(t, counts, map[string]int{"G-1/T-2": 1, "G-1/T-1": 1, "": 1})
	checkRevertReview(t, f.s, id)
}

func closeRevertTarget(t *testing.T, f revertRequestFixture) {
	t.Helper()
	// This fixture has no merge run for the original goal-review Task.
	compareSQL(t, f.db, "UPDATE tasks SET status='ready',merged_commit=NULL WHERE goal_id='G-1' AND id='T-5'")
	count, err := f.s.CloseGoal(t.Context(), "G-1", "withdrawn", "human")
	designOK(t, err)
	compareEqual(t, count, 1)
}

func sendRevertRequest(t *testing.T, f revertRequestFixture, mode, arg string, out io.Writer) (int, error) {
	ctx := contractContext(t)
	actions := f.actions()
	if mode == "cli" {
		return goalRevertCommand(ctx, f.s, arguments{project: f.project, values: []string{arg}}, out, actions.open)
	}
	homeProject, _ := executionTestProject(t)
	home, err := os.UserHomeDir()
	designOK(t, err)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: f.project, Prefix: "RV"}})
	c := newConsoleControl(ctx, homeProject, "", newConsoleSignals(ctx))
	before := projectDBImage(t, homeProject)
	code, err := c.goalRevert(ctx, consoleTarget{Path: f.project, Store: f.s}, arg, out, actions.open)
	if projectDBImage(t, homeProject) != before {
		t.Fatal("external revert changed console project")
	}
	return code, err
}

func checkRevertRegistration(t *testing.T, f revertRequestFixture, id string, target, done graph.Goal, review bool, output string) {
	ctx := context.Background()
	goal, err := f.s.Goal(ctx, id)
	designOK(t, err)
	numbers := goalNumbers(f.project)
	wantSpec := fmt.Sprintf("Target Goal: %s\nCompleted dependent Goals: %s", numbers.Label(target.Seq), numbers.Label(done.Seq))
	if goal.Title != "Revert Goal" || goal.Spec != wantSpec || goal.Issue != 0 || output != numbers.Label(goal.Seq)+"\n" {
		t.Fatal("registered card or output", goal, output, wantSpec)
	}
	oldTasks, err := f.s.Tasks(ctx, "G-1")
	designOK(t, err)
	byID := map[string]graph.Task{}
	for _, task := range oldTasks {
		byID[task.ID] = task
	}
	order := []graph.Task{byID["T-2"], byID["T-1"]}
	if review {
		order = append([]graph.Task{byID["T-5"]}, order...)
	}
	newTasks, err := f.s.Tasks(ctx, id)
	designOK(t, err)
	if len(newTasks) != len(order)+1 {
		t.Fatal("did not exclude empty landings or add review", newTasks)
	}
	reviewTask := newTasks[len(order)]
	wantEdges := []graph.Edge{}
	for i, task := range order {
		reversed := newTasks[i]
		checkRevertTask(t, f, reversed, task)
		state, err := f.s.TaskExecution(ctx, graph.TaskRef{GoalID: id, ID: reversed.ID})
		if err != nil || !state.Selected {
			t.Fatal("revert was not selected", reversed, state, err)
		}
		wantEdges = append(wantEdges, graph.Edge{GoalID: id, FromGoal: id, From: reversed.ID, To: reviewTask.ID})
		if i > 0 {
			wantEdges = append(wantEdges, graph.Edge{GoalID: id, FromGoal: id, From: newTasks[i-1].ID, To: reversed.ID})
		}
	}
	edges, err := f.s.Edges(ctx, id)
	designOK(t, err)
	compareEqual(t, edgeSet(edges), edgeSet(wantEdges))
	checkRevertReview(t, f.s, id)
}

func checkRevertReview(t *testing.T, s *store.Store, id string) {
	ctx := context.Background()
	tasks, err := s.Tasks(ctx, id)
	designOK(t, err)
	var auto graph.Task
	found := false
	for _, task := range tasks {
		if task.GoalReview {
			auto, found = task, true
		}
	}
	if !found {
		t.Fatal("missing automatic review", tasks)
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: id, ID: auto.ID})
	if err != nil || !state.Selected || auto.Reverts != "" || len(auto.Allowed) != 0 {
		t.Fatal("automatic review", auto, state, err)
	}
}

func edgeSet(edges []graph.Edge) map[graph.Edge]bool {
	set := map[graph.Edge]bool{}
	for _, edge := range edges {
		set[edge] = true
	}
	return set
}

func checkRevertTask(t *testing.T, f revertRequestFixture, task, target graph.Task) {
	head := target.MergedCommit
	wantSpec := fmt.Sprintf("Target Task: T-%d · G-1/%s\nRange: %s..%s\n\nThe engine has placed the revert commit in the worktree. If nothing needs changing, submit immediately. If a conflict round opens, resolve it while respecting the intent of both the revert and subsequent main changes, and do not add changes outside the revert. The gate runs all checks.", target.Seq, target.ID, f.repo.from[head], head)
	if task.Reverts != "G-1/"+target.ID || task.Title != "Revert Task" || task.Spec != wantSpec || len(task.Allowed) != 0 {
		t.Fatal("revert Task fields", task, wantSpec)
	}
	wantTouches := []string{"core/first.go"}
	switch target.ID {
	case "T-2":
		wantTouches = []string{"core/second/"}
	case "T-5":
		wantTouches = []string{"core/review.go"}
	}
	compareEqual(t, task.Touches, wantTouches)
}

func caseGoalRevertRejections(t *testing.T) {
	for _, name := range []string{"not done", "closed without merge", "empty range", "protected paths", "mismatch", "unrelated", "open", "revert", "files", "ancestor"} {
		t.Run(name, func(t *testing.T) {
			testHome(t)
			f := newRevertRequest(t, false)
			wantCode, message := prepareRevertRejection(t, f, name)
			before := projectDBImage(t, f.project)
			actions := f.actions()
			actions.start = func(string) error { t.Error("rejected request started"); return nil }
			var out bytes.Buffer
			code, err := goalRevert(contractContext(t), f.s, f.project, "G-1", &out, actions)
			if code != wantCode || err == nil || !strings.Contains(err.Error(), message) || out.Len() != 0 || projectDBImage(t, f.project) != before {
				t.Fatalf("%s: %d %v output=%s; expected %d %s without writes", name, code, err, &out, wantCode, message)
			}
		})
	}
}

func prepareRevertRejection(t *testing.T, f revertRequestFixture, name string) (int, string) {
	switch name {
	case "not done":
		compareSQL(t, f.db, "UPDATE tasks SET status='ready',merged_commit=NULL WHERE goal_id='G-1' AND id='T-5'")
		return 2, "완료되거나 닫힌 Goal"
	case "closed without merge":
		closeRevertTarget(t, f)
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='G-1'")
		return 2, "되돌릴 변경"
	case "no merge":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='G-1'")
		return 2, "되돌릴 변경"
	case "empty range":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='G-1' AND task_id!='T-3'")
		return 2, "되돌릴 변경"
	case "protected paths":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='G-1' AND task_id!='T-4'")
		return 2, "되돌릴 변경"
	case "open dependent":
		f.dependent(t, "dependent", "pending")
		return 2, "열린 의존 Goal"
	case "mismatch":
		compareSQL(t, f.db, "UPDATE tasks SET merged_commit=? WHERE goal_id='G-1' AND id='T-1'", revertHash(9))
		return 1, "lacks its main range"
	case "unrelated":
		f.repo.failure = name
		return 1, "조상 관계"
	default:
		f.repo.failure = name
		return 1, "Git failed"
	}
}

func caseGoalRevertRouting(t *testing.T) {
	for _, args := range [][]string{{"goal", "revert"}, {"goal", "revert", "G-1", "extra"}} {
		code, out, stderr := invoke(t, t.TempDir(), args...)
		if code != 2 || out != "" || stderr == "" {
			t.Fatal("revert requires one argument", args, code, out, stderr)
		}
	}
	for _, name := range []string{"not done", "no merge", "open dependent"} {
		t.Run(name, func(t *testing.T) {
			testHome(t)
			f := newRevertRequest(t, false)
			_, message := prepareRevertRejection(t, f, name)
			before := projectDBImage(t, f.project)
			code, out, stderr := invoke(t, f.project, "goal", "revert", "G-1")
			if code != 2 || out != "" || !strings.Contains(stderr, message) || projectDBImage(t, f.project) != before {
				t.Fatal("CLI routing", code, out, stderr)
			}
			homeProject, homeStore := executionTestProject(t)
			home, err := os.UserHomeDir()
			designOK(t, err)
			writeConsoleSourceRegistry(t, home, []projectEntry{{Path: f.project}})
			source := consoleProjectSources(homeProject).Sources[1].ID
			h := uiHandler(homeStore, homeProject, "127.0.0.1:1234", "127.0.0.1:1")
			homeBefore := projectDBImage(t, homeProject)
			response := projectRequest(h, "POST", "/goal/revert?project="+source, "application/x-www-form-urlencoded", "goal=G-1")
			if response.Code != 400 || !strings.Contains(response.Body.String(), message) || projectDBImage(t, f.project) != before || projectDBImage(t, homeProject) != homeBefore {
				t.Fatal("HTTP routing", response.Code, response.Body)
			}
		})
	}
}

func caseGoalRevertStartFailure(t *testing.T) {
	testHome(t)
	f := newRevertRequest(t, false)
	actions := f.actions()
	startErr := errors.New("engine start failed")
	actions.start = func(string) error { return startErr }
	var out bytes.Buffer
	code, err := goalRevert(contractContext(t), f.s, f.project, "G-1", &out, actions)
	if code != 1 || !errors.Is(err, startErr) {
		t.Fatal(code, err)
	}
	revertID, found, readErr := f.s.RevertGoal(context.Background(), "G-1")
	designOK(t, readErr)
	if !found {
		t.Fatal("revert goal not found")
	}
	goal, readErr := f.s.Goal(context.Background(), revertID)
	designOK(t, readErr)
	label := goalNumbers(f.project).Label(goal.Seq)
	if out.String() != label+"\n" || !strings.Contains(err.Error(), label) {
		t.Fatal("registered number missing", &out, err)
	}
	tasks, readErr := f.s.Tasks(context.Background(), goal.ID)
	designOK(t, readErr)
	if len(tasks) != 3 {
		t.Fatal("start failure rolled back registration", tasks)
	}
}
