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
	if r.from[to] != from || !strings.HasPrefix(message, "Revert target/") {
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
	for _, id := range []string{"older", "newer", "unchanged", "protected"} {
		tasks = append(tasks, graph.Task{GoalID: "target", ID: id, Title: "User task " + id, Spec: "User specification", Status: graph.ReadyStatus, Touches: []string{"core/"}, Allowed: []string{"core/"}})
	}
	designOK(t, s.AddGoal(context.Background(), graph.Goal{ID: "target", Title: "User Goal", Spec: "User Goal specification", Design: "Original design"}, tasks, nil))
	compareSQL(t, f.db, "UPDATE tasks SET status='done',merged_commit=? WHERE goal_id='target'", revertHash(4))
	// The earlier run belongs to the later landing, not the earlier landing.
	f.landing(t, "newer", 1, 2)
	f.landing(t, "older", 0, 1)
	f.landing(t, "unchanged", 3, 3)
	f.landing(t, "protected", 3, 4)
	f.repo.files[revertHash(1)] = []string{"core/first.go"}
	for i := range 60 {
		f.repo.files[revertHash(2)] = append(f.repo.files[revertHash(2)], fmt.Sprintf("core/second/file%d.go", i))
	}
	if review {
		f.landing(t, "goal-review", 4, 5)
		f.repo.files[revertHash(5)] = []string{"core/review.go"}
	}
	return f
}

func (f revertRequestFixture) landing(t *testing.T, task string, from, to int) {
	ctx := context.Background()
	id, err := f.s.StartRun(ctx, store.Run{GoalID: "target", TaskID: task, Attempt: 1, Round: 1, Stage: "merge", StartedAt: compareAt(1)})
	designOK(t, err)
	result, err := json.Marshal(map[string]string{"expected_old": revertHash(from), "new": revertHash(to)})
	designOK(t, err)
	designOK(t, f.s.FinishRun(ctx, id, "succeeded", "", string(result), compareAt(2)))
	compareSQL(t, f.db, "UPDATE tasks SET merged_commit=? WHERE goal_id='target' AND id=?", revertHash(to), task)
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

func (f revertRequestFixture) dependent(t *testing.T, id, status string) graph.Goal {
	ctx := context.Background()
	designOK(t, f.s.AddGoal(ctx, graph.Goal{ID: id}, []graph.Task{{GoalID: id, ID: "one", Status: graph.Pending}}, []graph.Edge{{GoalID: id, FromGoal: "target", From: "older", To: "one"}}))
	if status == "done" {
		compareSQL(t, f.db, "UPDATE tasks SET status='done',merged_commit=? WHERE goal_id=?", revertHash(6), id)
	}
	if status == "closed" {
		_, err := f.s.CloseGoal(ctx, id, "withdrawn", "human")
		designOK(t, err)
	}
	goal, err := f.s.Goal(ctx, id)
	designOK(t, err)
	return goal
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
			designOK(t, f.s.AddGoal(ctx, graph.Goal{ID: "target"}, []graph.Task{{GoalID: "target", ID: "a", Status: graph.ReadyStatus}}, nil))
			var labels []string
			for i := range n {
				id := fmt.Sprintf("dep-%02d", i)
				designOK(t, f.s.AddGoal(ctx, graph.Goal{ID: id}, []graph.Task{{GoalID: id, ID: "t", Status: graph.ReadyStatus}}, []graph.Edge{{GoalID: id, FromGoal: "target", From: "a", To: "t"}}))
				finishWaitsTask(t, f.s, graph.TaskRef{GoalID: id, ID: "t"})
				goal, err := f.s.Goal(ctx, id)
				designOK(t, err)
				labels = append(labels, goalNumbers(f.project).Label(goal.Seq))
			}
			designOK(t, f.s.AddGoal(ctx, graph.Goal{ID: "withdrawn"}, []graph.Task{{GoalID: "withdrawn", ID: "t", Status: graph.Pending}}, []graph.Edge{{GoalID: "withdrawn", FromGoal: "target", From: "a", To: "t"}}))
			_, err := f.s.CloseGoal(ctx, "withdrawn", "closed", "human")
			designOK(t, err)
			f.install(t)
			got, err := revertDependents(ctx, f.s, f.project, "target")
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
			original, err := f.s.Tasks(ctx, "target")
			designOK(t, err)
			target, err := f.s.Goal(ctx, "target")
			designOK(t, err)
			arg := "target"
			if mode == "console" {
				arg = strings.ToLower(goalNumbers(f.project).Label(target.Seq))
			}
			t.Setenv("PATH", t.TempDir())
			var out bytes.Buffer
			code, err := sendRevertRequest(t, f, mode, arg, &out)
			if code != 0 || err != nil {
				t.Fatalf("request: %d %v output=%s", code, err, &out)
			}
			awaitSignal(t, wake)
			id := fmt.Sprintf("revert-%d", target.Seq)
			checkRevertRegistration(t, f, id, done, mode == "console", out.String())
			after, err := f.s.Tasks(ctx, "target")
			designOK(t, err)
			compareEqual(t, after, original)
			afterGoal, err := f.s.Goal(ctx, "target")
			designOK(t, err)
			compareEqual(t, afterGoal, target)
			before := projectDBImage(t, f.project)
			out.Reset()
			code, err = sendRevertRequest(t, f, mode, "target", &out)
			if code != 2 || err == nil || out.Len() != 0 || projectDBImage(t, f.project) != before {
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
	code, err := sendRevertRequest(t, f, "cli", "target", &out)
	if code != 0 || err != nil {
		t.Fatalf("revert closed Goal: %d %v output=%s", code, err, &out)
	}
	awaitSignal(t, wake)
	ctx := t.Context()
	target, err := f.s.Goal(ctx, "target")
	designOK(t, err)
	id := fmt.Sprintf("revert-%d", target.Seq)
	tasks, err := f.s.Tasks(ctx, id)
	designOK(t, err)
	counts := map[string]int{}
	for _, task := range tasks {
		counts[task.Reverts]++
	}
	compareEqual(t, counts, map[string]int{"target/newer": 1, "target/older": 1, "": 1})
	checkRevertReview(t, f.s, id)
}

func closeRevertTarget(t *testing.T, f revertRequestFixture) {
	t.Helper()
	// This fixture has no merge run for the original goal-review Task.
	compareSQL(t, f.db, "UPDATE tasks SET status='ready',merged_commit=NULL WHERE goal_id='target' AND id='goal-review'")
	count, err := f.s.CloseGoal(t.Context(), "target", "withdrawn", "human")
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
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: f.project, Prefix: "G"}})
	c := newConsoleControl(ctx, homeProject, "", newConsoleSignals(ctx))
	before := projectDBImage(t, homeProject)
	code, err := c.goalRevert(ctx, consoleTarget{Path: f.project, Store: f.s}, arg, out, actions.open)
	if projectDBImage(t, homeProject) != before {
		t.Fatal("external revert changed console project")
	}
	return code, err
}

func checkRevertRegistration(t *testing.T, f revertRequestFixture, id string, done graph.Goal, review bool, output string) {
	ctx := context.Background()
	goal, err := f.s.Goal(ctx, id)
	designOK(t, err)
	wantSpec := fmt.Sprintf("Target Goal: G-%s\nCompleted dependent Goals: %s", strings.TrimPrefix(id, "revert-"), goalNumbers(f.project).Label(done.Seq))
	if goal.Title != "Revert Goal" || goal.Spec != wantSpec || goal.Issue != 0 || output != goalNumbers(f.project).Label(goal.Seq)+"\n" {
		t.Fatal("registered card or output", goal, output, wantSpec)
	}
	oldTasks, err := f.s.Tasks(ctx, "target")
	designOK(t, err)
	byID := map[string]graph.Task{}
	for _, task := range oldTasks {
		byID[task.ID] = task
	}
	order := []graph.Task{byID["newer"], byID["older"]}
	if review {
		order = append([]graph.Task{byID["goal-review"]}, order...)
	}
	newTasks, err := f.s.Tasks(ctx, id)
	designOK(t, err)
	if len(newTasks) != len(order)+1 {
		t.Fatal("did not exclude empty landings or add review", newTasks)
	}
	wantEdges := []graph.Edge{}
	for i, task := range order {
		reversedID := fmt.Sprintf("t%d", task.Seq)
		reversed, err := f.s.Task(ctx, graph.TaskRef{GoalID: id, ID: reversedID})
		designOK(t, err)
		checkRevertTask(t, f, reversed, task)
		state, err := f.s.TaskExecution(ctx, graph.TaskRef{GoalID: id, ID: reversedID})
		if err != nil || !state.Selected {
			t.Fatal("revert was not selected", reversed, state, err)
		}
		wantEdges = append(wantEdges, graph.Edge{GoalID: id, FromGoal: id, From: reversedID, To: "goal-review"})
		if i > 0 {
			wantEdges = append(wantEdges, graph.Edge{GoalID: id, FromGoal: id, From: fmt.Sprintf("t%d", order[i-1].Seq), To: reversedID})
		}
	}
	edges, err := f.s.Edges(ctx, id)
	designOK(t, err)
	compareEqual(t, edgeSet(edges), edgeSet(wantEdges))
	checkRevertReview(t, f.s, id)
}

func checkRevertReview(t *testing.T, s *store.Store, id string) {
	ctx := context.Background()
	auto, err := s.Task(ctx, graph.TaskRef{GoalID: id, ID: "goal-review"})
	designOK(t, err)
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: id, ID: "goal-review"})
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
	wantSpec := fmt.Sprintf("Target Task: T-%d · target/%s\nRange: %s..%s\n\nThe engine has placed the revert commit in the worktree. If nothing needs changing, submit immediately. If a conflict round opens, resolve it while respecting the intent of both the revert and subsequent main changes, and do not add changes outside the revert. The gate runs all checks.", target.Seq, target.ID, f.repo.from[head], head)
	if task.Reverts != "target/"+target.ID || task.Title != "Revert Task" || task.Spec != wantSpec || len(task.Allowed) != 0 {
		t.Fatal("revert Task fields", task, wantSpec)
	}
	wantTouches := []string{"core/first.go"}
	switch target.ID {
	case "newer":
		wantTouches = []string{"core/second/"}
	case "goal-review":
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
			code, err := goalRevert(contractContext(t), f.s, f.project, "target", &out, actions)
			if code != wantCode || err == nil || !strings.Contains(err.Error(), message) || out.Len() != 0 || projectDBImage(t, f.project) != before {
				t.Fatalf("%s: %d %v output=%s; expected %d %s without writes", name, code, err, &out, wantCode, message)
			}
		})
	}
}

func prepareRevertRejection(t *testing.T, f revertRequestFixture, name string) (int, string) {
	switch name {
	case "not done":
		compareSQL(t, f.db, "UPDATE tasks SET status='ready',merged_commit=NULL WHERE goal_id='target' AND id='goal-review'")
		return 2, "완료되거나 닫힌 Goal"
	case "closed without merge":
		closeRevertTarget(t, f)
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='target'")
		return 2, "되돌릴 변경"
	case "no merge":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='target'")
		return 2, "되돌릴 변경"
	case "empty range":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='target' AND task_id!='unchanged'")
		return 2, "되돌릴 변경"
	case "protected paths":
		compareSQL(t, f.db, "DELETE FROM runs WHERE goal_id='target' AND task_id!='protected'")
		return 2, "되돌릴 변경"
	case "open dependent":
		f.dependent(t, "dependent", "pending")
		return 2, "열린 의존 Goal"
	case "mismatch":
		compareSQL(t, f.db, "UPDATE tasks SET merged_commit=? WHERE goal_id='target' AND id='older'", revertHash(9))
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
	for _, args := range [][]string{{"goal", "revert"}, {"goal", "revert", "target", "extra"}} {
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
			code, out, stderr := invoke(t, f.project, "goal", "revert", "target")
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
			response := projectRequest(h, "POST", "/goal/revert?project="+source, "application/x-www-form-urlencoded", "goal=target")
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
	code, err := goalRevert(contractContext(t), f.s, f.project, "target", &out, actions)
	if code != 1 || !errors.Is(err, startErr) {
		t.Fatal(code, err)
	}
	target, readErr := f.s.Goal(context.Background(), "target")
	designOK(t, readErr)
	goal, readErr := f.s.Goal(context.Background(), fmt.Sprintf("revert-%d", target.Seq))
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
