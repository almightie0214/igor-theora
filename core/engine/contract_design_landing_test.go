package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type designPullHost struct {
	*pullHost
	f        *fixture
	merges   []string
	land     bool
	mergeErr error
}

func (h *designPullHost) CreatePull(ctx context.Context, base, branch, title, bodyFile string) (int, string, []gitops.CommandResult, error) {
	if !strings.HasPrefix(branch, "theora/design/") {
		return h.pullHost.CreatePull(ctx, base, branch, title, bodyFile)
	}
	body, err := os.ReadFile(bodyFile)
	if err != nil || branch != "theora/design/g1" || title != "Design g1" || len(body) == 0 {
		return 0, "", nil, fmt.Errorf("설계 PR 대상/제목/본문: %s %s %s: %v", branch, title, body, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.createErr != nil {
		return 0, "", nil, h.createErr
	}
	h.created++
	head, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
	pr := gitops.Pull{Number: h.created, URL: fmt.Sprintf("https://github.com/test/repo/pull/%d", h.created), State: "OPEN", HeadRefOid: head, MergeStateStatus: "BLOCKED"}
	h.pulls[base+":"+branch] = append(h.pulls[base+":"+branch], pr)
	return pr.Number, pr.URL, nil, err
}

func (h *designPullHost) MergePull(ctx context.Context, n int, head string) ([]gitops.CommandResult, error) {
	actual, err := h.git.RemoteBranchHead(ctx, "fixture", "theora/design/g1")
	if err != nil || actual != head || n < 1 {
		return nil, fmt.Errorf("설계 병합 head 불일치: %s/%s #%d: %v", head, actual, n, err)
	}
	h.merges = append(h.merges, head)
	if h.land && h.mergeErr == nil {
		landPull(h.f, h.pullHost, "theora/design/g1", h.f.publishedHead(), head, false)
	}
	return nil, h.mergeErr
}

func newDesignPull(t *testing.T) (*fixture, *designPullHost) {
	f, host, _ := newPullFixture(t, oneTask())
	h := &designPullHost{pullHost: host, f: f}
	f.deps.Pulls = h
	f.e = New(f.deps)
	return f, h
}

func designSnapshot(t *testing.T, f *fixture, h *designPullHost) gitops.Pull {
	prs, _, _, err := h.PullsForBranch(f.ctx, "main", "theora/design/g1")
	if err != nil || len(prs) == 0 {
		t.Fatal("설계 PR 없음", prs, err)
	}
	return prs[0]
}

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

func assertDesignHeld(t *testing.T, f *fixture, h *designPullHost) {
	if len(f.runs("t1")) != 0 || designCard(t, f).DesignPublished != "" || len(h.autos) != 0 {
		t.Fatal("main 확인 전 admission/auto-merge", f.runs("t1"), designCard(t, f), h.autos)
	}
	for _, call := range f.calls("PushCommit") {
		if strings.HasSuffix(call, " main]") {
			t.Fatal("설계 main 직접 push", call)
		}
	}
}

func caseDesignPullPublication(t *testing.T) {
	f, h := newDesignPull(t)
	entered, _ := holdControlTask(f, "t1")
	updateDesign(t, f, "Design A\n")
	f.tick()
	first := designSnapshot(t, f, h).HeadRefOid
	assertDesignHeld(t, f, h)
	commits := len(f.calls("CommitGoalDesign"))
	f.tick()
	designRetry(f)
	if len(h.merges) != 0 || h.created != 1 || len(f.calls("CommitGoalDesign")) != commits {
		t.Fatal("BLOCKED 재시도에서 병합/새 commit", h.merges, h.created)
	}
	moved := pullCommitFor(f, f.base, "other.txt")
	f.git.(*fakeGit).moveRemote("main", moved)
	h.pulls["main:theora/design/g1"][0].MergeStateStatus = "BEHIND"
	designRetry(f)
	next := designSnapshot(t, f, h).HeadRefOid
	included, err := f.git.IsAncestor(f.ctx, first, next)
	if err != nil || !included || next == first || len(f.calls("CommitGoalDesign")) != commits+1 || h.created != 1 {
		t.Fatal("BEHIND에서 후손으로 갱신하지 않음", first, next, err)
	}
	assertDesignHeld(t, f, h)
	h.pulls["main:theora/design/g1"][0].MergeStateStatus = "CLEAN"
	designRetry(f)
	if len(h.merges) != 1 || h.merges[0] != next {
		t.Fatal("병합 가능 설계의 head를 요청하지 않음", h.merges)
	}
	assertDesignHeld(t, f, h)
	h.land = true
	designRetry(f)
	assertDesignHeld(t, f, h)
	designRetry(f)
	awaitSignal(t, f.waitCtx, entered)
	if designCard(t, f).DesignPublished != store.DesignHash("Design A\n") || len(h.autos) != 0 {
		t.Fatal("병합 뒤 표식/Task 시작", designCard(t, f), h.autos)
	}
	assertStartedDesign(t, f, "t1", "Design A\n")
}

func caseDesignPullBoundaries(t *testing.T) {
	for _, mode := range []string{"remote_same", "remote_changed", "create_error", "merge_error", "revert", "delayed", "delayed_fetch_error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			switch mode {
			case "remote_same", "remote_changed":
				checkDesignRemoteHead(t, mode == "remote_same")
			case "create_error", "merge_error":
				checkDesignPullError(t, mode == "create_error")
			default:
				checkDesignRevert(t, mode)
			}
		})
	}
}

func checkDesignRemoteHead(t *testing.T, same bool) {
	f, h := newDesignPull(t)
	entered, _ := holdControlTask(f, "t1")
	updateDesign(t, f, "Design A\n")
	f.tick()
	pr := designSnapshot(t, f, h)
	remote := pullCommitFor(f, pr.HeadRefOid, "human.txt")
	if !same {
		card := designCard(t, f)
		card.Design = "Design B\n"
		var err error
		remote, err = f.e.designCommit(f.ctx, card, remote)
		if err != nil {
			t.Fatal(err)
		}
	}
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.remoteCommits[remote] = g.state.commits[remote]
	delete(g.state.commits, remote)
	g.state.remote["theora/design/g1"] = remote
	g.state.remote["refs/pull/1/head"] = remote
	g.state.mu.Unlock()
	commits := len(f.calls("CommitGoalDesign"))
	h.pulls["main:theora/design/g1"][0].MergeStateStatus = "CLEAN"
	h.land = true
	designRetry(f)
	if len(f.calls("FetchPullHead")) != 1 || len(h.merges) != 1 {
		t.Fatal("원격 전용 head를 확보하지 않음", f.calls("FetchPullHead"), h.merges)
	}
	next := h.merges[0]
	included, err := f.git.IsAncestor(f.ctx, remote, next)
	if err != nil || !included || (next == remote) != same || (len(f.calls("CommitGoalDesign")) == commits) != same {
		t.Fatal("원격 head hash에 따른 재사용/후손 갱신", same, next, remote, err)
	}
	assertDesignHeld(t, f, h)
	designRetry(f)
	awaitSignal(t, f.waitCtx, entered)
	assertStartedDesign(t, f, "t1", "Design A\n")
}

func checkDesignPullError(t *testing.T, create bool) {
	f, h := newDesignPull(t)
	holdControlTask(f, "t1")
	updateDesign(t, f, "Design A\n")
	if create {
		h.createErr = errors.New("create denied")
	}
	f.tick()
	if !create {
		h.pulls["main:theora/design/g1"][0].MergeStateStatus = "CLEAN"
		h.mergeErr = errors.New("merge denied")
		designRetry(f)
	}
	assertDesignHeld(t, f, h)
	if !strings.Contains(f.log.String(), "design publication failed") {
		t.Fatal("gh 실패를 알리지 않음", f.log.String())
	}
	h.createErr, h.mergeErr, h.land = nil, nil, true
	designRetry(f)
	h.pulls["main:theora/design/g1"][0].MergeStateStatus = "CLEAN"
	designRetry(f)
	designRetry(f)
	if designCard(t, f).DesignPublished != store.DesignHash("Design A\n") || f.task("t1").Status != graph.Running {
		t.Fatal("실패 뒤 1분 재시도로 진행하지 않음", designCard(t, f), f.task("t1"))
	}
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

func checkDesignRevert(t *testing.T, mode string) {
	f, h := newDesignPull(t)
	slots := &slotBook{limit: 0}
	f.deps.Slots = slots
	f.e = New(f.deps)
	a := seedPublishedDesign(t, f, "Design A\n")
	updateDesign(t, f, "Design B\n")
	f.tick()
	h.pulls["main:theora/design/g1"][0].MergeStateStatus = "CLEAN"
	designRetry(f)
	b := h.merges[0]
	updateDesign(t, f, "Design A\n")
	f.e = New(f.deps)
	f.tick()
	merges := len(h.merges)
	designRetry(f)
	if len(h.merges) != merges || designCard(t, f).DesignPublished != store.DesignHash("Design A\n") || f.remoteHead() != a {
		t.Fatal("되돌린 설계의 이전 PR을 병합 요청함", h.merges, designCard(t, f))
	}
	if mode == "revert" {
		return
	}
	landPull(f, h.pullHost, "theora/design/g1", a, b, false)
	if f.remoteHead() != a {
		t.Fatal("fixture가 tracking ref까지 전진시킴")
	}
	entered, _ := holdControlTask(f, "t1")
	slots.limit = 1
	if mode == "delayed_fetch_error" {
		f.e.deps.Git = publicationGit{Git: f.git, fetch: func(context.Context, string, string) (gitops.CommandResult, error) {
			return gitops.CommandResult{}, errors.New("admission fetch denied")
		}}
	}
	f.tick()
	if len(f.runs("t1")) != 0 {
		t.Fatal("지연 병합/fetch 실패를 admission이 놓침", f.runs("t1"))
	}
	f.e.deps.Git = f.git
	if mode == "delayed_fetch_error" {
		f.tick()
	}
	if designCard(t, f).DesignPublished != "" {
		t.Fatal("오래된 발행 표식을 비우지 않음", designCard(t, f))
	}
	h.land = true
	designRetry(f)
	if len(f.runs("t1")) != 0 {
		t.Fatal("A를 다시 fetch하기 전 시작")
	}
	h.pulls["main:theora/design/g1"][1].MergeStateStatus = "CLEAN"
	designRetry(f)
	designRetry(f)
	awaitSignal(t, f.waitCtx, entered)
	if len(f.runs("t1")) == 0 {
		t.Fatal("A 재발행 뒤 시작 안 됨", designCard(t, f), h.merges, f.log.String())
	}
	assertStartedDesign(t, f, "t1", "Design A\n")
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
