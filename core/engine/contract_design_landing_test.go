package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func designRetry(f *fixture) {
	f.clock.advance(time.Minute)
	f.tick()
}

func designCard(t *testing.T, f *fixture) graph.Goal {
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	return goal
}

func seedPublishedDesign(t *testing.T, f *fixture, body string) string {
	updateDesign(t, f, body)
	head, err := f.e.designCommit(f.ctx, designCard(t, f), f.publishedHead())
	if err != nil {
		t.Fatal(err)
	}
	f.moveMain(head)
	if err := f.db.SetGoalDesignPublished(f.ctx, "g1", body, store.DesignHash(body)); err != nil {
		t.Fatal(err)
	}
	return head
}

func caseDesignAdmission(t *testing.T) {
	for _, id := range []string{"t1", "goal-review"} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fetch_error=%t", id, failed), func(t *testing.T) {
				t.Parallel()
				checkDesignAdmission(t, id, failed)
			})
		}
	}
	t.Run("waiting_slots", checkDesignWaitingSlots)
	t.Run("goal_fetch", checkDesignGoalFetch)
}

func checkDesignAdmission(t *testing.T, id string, failed bool) {
	f := newFixture(t, []graph.Task{{ID: id, Touches: []string{"t1.txt"}}}, nil)
	a := seedPublishedDesign(t, f, "Design A\n")
	card := designCard(t, f)
	card.Design = "Design B\n"
	b, err := f.e.designCommit(f.ctx, card, a)
	if err != nil {
		t.Fatal(err)
	}
	f.git.(*fakeGit).moveRemote("main", b)
	if failed {
		calls := 0
		f.e.deps.Git = publicationGit{Git: f.git, fetch: func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
			calls++
			if calls == 1 {
				return gitops.CommandResult{}, errors.New("fetch denied")
			}
			return f.git.Fetch(ctx, remote, branch)
		}}
	}
	f.tick()
	if len(f.runs(id)) != 0 {
		t.Fatal("오래된 tracking ref/표식으로 시작", f.runs(id))
	}
	f.e.deps.Git = f.git
	if failed {
		f.tick()
	}
	if designCard(t, f).DesignPublished != "" {
		t.Fatal("main의 다른 설계를 보고도 표식 유지", designCard(t, f))
	}
	entered := make(chan struct{}, 1)
	role := "implementer"
	if id == "goal-review" {
		role = "reviewer"
	}
	f.provider.set(id+"/"+role, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	designRetry(f)
	awaitSignal(t, f.waitCtx, entered)
	assertStartedDesign(t, f, id, "Design A\n")
}

func assertStartedDesign(t *testing.T, f *fixture, id, body string) {
	stage := "prepare"
	if id == "goal-review" {
		stage = "goal_review"
	}
	runs := runsAt(f.runs(id), stage)
	if len(runs) == 0 {
		t.Fatal("설계 재발행 뒤에도 시작하지 않음", f.runs(id))
	}
	path := runs[0].Worktree
	if id == "goal-review" {
		path = filepath.Join(f.dir, ".theora", "worktrees", "release")
	}
	head := f.treeHead(path)
	if got := f.fileAt(head, "docs/design/g1.md"); got != body {
		t.Fatal("실제 시작 worktree의 설계", got, body)
	}
}

func checkDesignGoalFetch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	seedPublishedDesign(t, f, "Design A\n")
	release := make(chan struct{})
	defer close(release)
	f.e.beforeAttempt = func() { <-release }
	before := len(f.calls("Fetch"))
	f.tick()
	if len(f.e.active) != 2 || len(f.calls("Fetch")) != before+1 {
		t.Fatal("동일 Goal admission의 fetch는 tick당 한 번", f.calls("Fetch"), len(f.e.active))
	}
}

func caseDesignAdmissionIsolation(t *testing.T) {
	for _, failed := range []bool{true, false} {
		t.Run(fmt.Sprintf("fetch_error=%t", failed), func(t *testing.T) {
			t.Parallel()
			checkDesignAdmissionIsolation(t, failed)
		})
	}
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("deselection/hash_changed=%t", changed), func(t *testing.T) {
			t.Parallel()
			checkDesignDeselection(t, changed)
		})
	}
}

func checkDesignAdmissionIsolation(t *testing.T, failed bool) {
	f := newFixture(t, oneTask(), nil)
	seedPublishedDesign(t, f, "Design A\n")
	for _, id := range []string{"g2", "g3"} {
		addExecutionGoal(t, f, id, []graph.Task{{ID: id, Touches: []string{"t1.txt"}}}, nil)
	}
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g3","goal":{"design":"Design C\n"}}`), "human"); err != nil {
		t.Fatal(err)
	}
	card, err := f.db.Goal(f.ctx, "g3")
	if err != nil {
		t.Fatal(err)
	}
	head, err := f.e.designCommit(f.ctx, card, f.publishedHead())
	if err != nil {
		t.Fatal(err)
	}
	f.moveMain(head)
	if err := f.db.SetGoalDesignPublished(f.ctx, card.ID, card.Design, store.DesignHash(card.Design)); err != nil {
		t.Fatal(err)
	}
	if !failed {
		card = designCard(t, f)
		card.Design = "Design B\n"
		head, err = f.e.designCommit(f.ctx, card, head)
		if err != nil {
			t.Fatal(err)
		}
		f.git.(*fakeGit).moveRemote("main", head)
	}
	calls := 0
	f.e.deps.Git = publicationGit{Git: f.git, fetch: func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
		calls++
		if failed && calls == 1 {
			return gitops.CommandResult{}, errors.New("admission fetch denied")
		}
		return f.git.Fetch(ctx, remote, branch)
	}}
	entered, _ := holdControlTask(f, "g2")
	release := make(chan struct{})
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	arrival := release
	f.e.beforeAttempt = func() { <-arrival }
	f.tick()
	if calls != 1 || f.e.active[taskKey{"g2", "g2"}] == nil || len(f.e.active) != 1 {
		t.Fatal("보류 Goal의 touches가 다른 Goal을 막거나 대기 Goal을 fetch함", calls, f.e.active)
	}
	close(release)
	release = nil
	awaitSignal(t, f.waitCtx, entered)
	if task := reviewTask(f, "g2", "g2"); task.Status != graph.Running || len(runsAt(f.runs("t1"), "prepare")) != 0 {
		t.Fatal("설계 확인 실패가 다른 Goal의 실제 시작을 막음", task, f.runs("t1"))
	}
}

func newDesignDeselection(t *testing.T, changed bool) *fixture {
	f := newFixture(t, oneTask(), nil)
	seedPublishedDesign(t, f, "Design A\n")
	addExecutionGoal(t, f, "g2", []graph.Task{{ID: "g2", Touches: []string{"g2.txt"}}}, nil)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g2","goal":{"design":"Design B\n"}}`), "human"); err != nil {
		t.Fatal(err)
	}
	card, err := f.db.Goal(f.ctx, "g2")
	if err != nil {
		t.Fatal(err)
	}
	head, err := f.e.designCommit(f.ctx, card, f.publishedHead())
	if err != nil {
		t.Fatal(err)
	}
	f.moveMain(head)
	if err := f.db.SetGoalDesignPublished(f.ctx, card.ID, card.Design, store.DesignHash(card.Design)); err != nil {
		t.Fatal(err)
	}
	if changed {
		card.Design = "Changed B\n"
		head, err = f.e.designCommit(f.ctx, card, head)
		if err != nil {
			t.Fatal(err)
		}
		f.git.(*fakeGit).moveRemote("main", head)
	}
	return f
}

func checkDesignDeselection(t *testing.T, changed bool) {
	f := newDesignDeselection(t, changed)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	calls := 0
	f.e.deps.Git = publicationGit{Git: f.git, fetch: func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
		calls++
		if calls == 1 {
			selectExecution(t, f, "task", "stop", "g1/t1")
		}
		return f.git.Fetch(ctx, remote, branch)
	}}
	entered, _ := holdControlTask(f, "g2")
	dispatch := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(dispatch)
		}
	}()
	f.e.beforeAttempt = func() { <-dispatch }
	f.tick()
	if calls != 1 || len(f.e.active) != 0 || reviewTask(f, "g2", "g2").Attempt != 0 {
		t.Fatal("선택 해제 뒤 미검증 Goal을 대체 dispatch함", calls, f.e.active)
	}
	close(dispatch)
	released = true
	f.tick()
	if changed {
		card, err := f.db.Goal(f.ctx, "g2")
		if err != nil || card.DesignPublished != "" || len(f.e.active) != 0 {
			t.Fatal("대체 후보의 다른 main 설계를 보류하지 않음", card, err, f.e.active)
		}
		designRetry(f)
	}
	awaitSignal(t, f.waitCtx, entered)
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "g2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepare := runsAt(runs, "prepare")
	if len(prepare) != 1 || f.fileAt(f.treeHead(prepare[0].Worktree), "docs/design/g2.md") != "Design B\n" {
		t.Fatal("대체 후보가 등록 설계의 base에서 시작하지 않음", runs)
	}
}

func checkDesignWaitingSlots(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	seedPublishedDesign(t, f, "Design A\n")
	f.e.deps.Slots = &slotBook{limit: 0}
	f.tick()
	before := len(f.calls("Fetch"))
	f.tick()
	if len(f.calls("Fetch")) != before || len(f.runs("t1")) != 0 {
		t.Fatal("자리 대기만 하는 tick에서 fetch", f.calls("Fetch"), f.runs("t1"))
	}
}
