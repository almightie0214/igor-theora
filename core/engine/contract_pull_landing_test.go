package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type pullClock struct {
	Clock
	waits chan chan struct{}
}

func (c *pullClock) Wait(ctx context.Context, d time.Duration) error {
	if d != 30*time.Second {
		return c.Clock.Wait(ctx, d)
	}
	next := make(chan struct{})
	select {
	case c.waits <- next:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-next:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type pullHost struct {
	mu         sync.Mutex
	git        Git
	repo       string
	pulls      map[string][]gitops.Pull
	created    int
	autos      []string
	disabled   int
	incomplete bool
	disableErr error
	autoErr    error
	createErr  error
	onList     func(string)
	onDisable  func()
}

func (h *pullHost) Repository() string { return h.repo }
func (h *pullHost) PullsForBranch(ctx context.Context, base, branch string) ([]gitops.Pull, bool, []gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onList != nil {
		h.onList(branch)
	}
	var out []gitops.Pull
	for _, pr := range h.pulls[base+":"+branch] {
		if pr.State == "OPEN" && !pr.IsCrossRepository {
			id, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
			if err != nil {
				return nil, false, nil, err
			}
			if id != "" {
				pr.HeadRefOid = id
			}
		}
		if pr.IsCrossRepository {
			out = append([]gitops.Pull{pr}, out...)
		} else {
			out = append(out, pr)
		}
	}
	return out, h.incomplete, []gitops.CommandResult{{Argv: []string{"gh", "pr", "list", "--base", base, "--head", branch}, Stdout: "fixture list"}}, nil
}
func (h *pullHost) CreatePull(ctx context.Context, base, branch, title, bodyFile string) (int, string, []gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	body, err := os.ReadFile(bodyFile)
	if err != nil || !strings.Contains(string(body), "g1/") || !strings.HasPrefix(title, "T-") {
		return 0, "", nil, fmt.Errorf("PR 본문/제목: %s: %v", body, err)
	}
	if h.createErr != nil {
		return 0, "", []gitops.CommandResult{{Argv: []string{"gh", "pr", "create"}, ExitCode: 1}}, h.createErr
	}
	h.created++
	id, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
	pr := gitops.Pull{Number: h.created, URL: fmt.Sprintf("https://github.com/test/repo/pull/%d", h.created), State: "OPEN", HeadRefOid: id}
	h.pulls[base+":"+branch] = append(h.pulls[base+":"+branch], pr)
	return pr.Number, pr.URL, []gitops.CommandResult{{Argv: []string{"gh", "pr", "create"}}}, err
}
func (h *pullHost) AutoMerge(ctx context.Context, n int, head string) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.autos = append(h.autos, head)
	for key, prs := range h.pulls {
		for i := range prs {
			if prs[i].Number == n {
				_, branch, _ := strings.Cut(key, ":")
				actual, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
				if err != nil || actual != head {
					return nil, fmt.Errorf("auto-merge의 검증 head 불일치: %s/%s: %v", actual, head, err)
				}
				prs[i].AutoMergeRequest = &struct{}{}
				prs[i].HeadRefOid = head
			}
		}
		h.pulls[key] = prs
	}
	exit := 0
	if h.autoErr != nil {
		exit = 1
	}
	return []gitops.CommandResult{{Argv: []string{"gh", "pr", "merge", fmt.Sprint(n), "--auto", "--match-head-commit", head}, ExitCode: exit}}, h.autoErr
}
func (h *pullHost) DisableAutoMerge(_ context.Context, n int) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.disabled++
	if h.onDisable != nil {
		h.mu.Unlock()
		h.onDisable()
		h.mu.Lock()
	}
	if h.disableErr == nil {
		for key, prs := range h.pulls {
			for i := range prs {
				if prs[i].Number == n {
					prs[i].AutoMergeRequest = nil
				}
			}
			h.pulls[key] = prs
		}
	}
	return []gitops.CommandResult{{Argv: []string{"gh", "pr", "merge", fmt.Sprint(n), "--disable-auto"}}}, h.disableErr
}
func (*pullHost) MergePull(context.Context, int, string) ([]gitops.CommandResult, error) {
	panic("예상하지 않은 MergePull")
}
func (*pullHost) RequiredChecks(context.Context, int) ([]gitops.PullCheck, []gitops.CommandResult, error) {
	panic("예상하지 않은 RequiredChecks")
}
func (*pullHost) FailedLog(context.Context, int) (string, bool, []gitops.CommandResult, error) {
	panic("예상하지 않은 FailedLog")
}

func newPullFixture(t *testing.T, tasks []graph.Task) (*fixture, *pullHost, *pullClock) {
	f := newFixture(t, tasks, nil)
	return attachPullFixture(f)
}

func attachPullFixture(f *fixture) (*fixture, *pullHost, *pullClock) {
	f.deps = f.e.deps
	h := &pullHost{git: f.git, repo: "github.com/test/repo", pulls: map[string][]gitops.Pull{}}
	c := &pullClock{Clock: f.clock, waits: make(chan chan struct{})}
	f.deps.Pulls, f.deps.Clock = h, c
	f.e = New(f.deps)
	return f, h, c
}
func pullWait(t *testing.T, f *fixture, c *pullClock) chan struct{} {
	return awaitSignal(t, f.waitCtx, c.waits)
}
func pullBranch(f *fixture, id string) string { _, b := f.e.taskTree(f.task(id), 1); return b }
func pullSnapshot(h *pullHost, branch string) gitops.Pull {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pulls["main:"+branch][0]
}
func pullCommitFor(f *fixture, parent string, extra string) string {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	files := fakeClone(g.state.commits[parent].files)
	files[extra] = []byte(extra)
	return g.state.commit([]string{parent}, files, extra)
}
func landPull(f *fixture, h *pullHost, branch, old, prHead string, squash bool) string {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	parents := []string{old, prHead}
	if squash {
		parents = parents[:1]
	}
	next := g.state.commit(parents, g.state.commits[prHead].files, "GitHub merge")
	g.state.remote["main"] = next
	g.state.mu.Unlock()
	h.mu.Lock()
	prs := h.pulls["main:"+branch]
	prs[0].State, prs[0].HeadRefOid, prs[0].AutoMergeRequest = "MERGED", prHead, nil
	prs[0].MergeCommit = &struct{ OID string }{next}
	h.pulls["main:"+branch] = prs
	h.mu.Unlock()
	return next
}
func lastPullIntent(t *testing.T, f *fixture) mergeValidated {
	runs := runsAt(f.runs("t1"), "merge")
	events, err := f.db.Events(f.waitCtx, runs[len(runs)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	values, err := readMergeValidated(events)
	if err != nil || len(values) == 0 {
		t.Fatal(values, err)
	}
	return values[len(values)-1]
}
func pullUnknown(t *testing.T, f *fixture) {
	runs := runsAt(f.runs("t1"), "merge")
	run := runs[len(runs)-1]
	if run.Status != "interrupted" || !strings.Contains(run.Result, `"publication_unknown":true`) || f.task("t1").Status != graph.Running {
		t.Fatal(run, f.task("t1"))
	}
}
func cancelPull(f *fixture) {
	for _, j := range f.e.active {
		j.cancel()
	}
	f.waitJobs()
}

func TestPullLanding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"merged_and_mutex", casePullMerged},
		{"behind", casePullBehind},
		{"restart", casePullRestart},
		{"offline_squash", casePullSquash},
		{"intent_kind", casePullIntentKind},
		{"stop", casePullStop},
		{"raced", casePullRaced},
		{"republication_race", casePullRepublishRace},
		{"open_auto", casePullOpenAuto},
		{"incomplete", casePullIncomplete},
		{"prior_attempt", casePullPriorAttempt},
		{"query_error", casePullQueryError},
		{"write_error", casePullWriteError},
		{"result_error", casePullResultError},
		{"unchanged", casePullUnchanged},
		{"unchanged_intent", casePullUnchangedIntent},
		{"unchanged_stop", casePullStoppedSuccess},
		{"rerun_limit", casePullRerunLimit},
	} {
		t.Run(tc.name, func(t *testing.T) { t.Parallel(); tc.run(t) })
	}
}

func casePullMerged(t *testing.T) {
	f, h, c := newPullFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}})
	f.tick()
	w1, w2 := pullWait(t, f, c), pullWait(t, f, c)
	if !f.e.mergeMu.TryLock() {
		t.Fatal("PR 대기가 merge 잠금을 점유합니다")
	}
	f.e.unlockMerge()
	if f.task("t1").Status != graph.Running || f.task("t2").Status != graph.Running {
		t.Fatal("PR 병합 전 완료")
	}
	for _, id := range []string{"t1", "t2"} {
		branch := pullBranch(f, id)
		pr := pullSnapshot(h, branch)
		if pr.AutoMergeRequest == nil {
			t.Fatal("auto-merge 없음")
		}
		old := f.publishedHead()
		landPull(f, h, branch, old, pr.HeadRefOid, false)
	}
	close(w1)
	close(w2)
	f.done()
	for _, id := range []string{"t1", "t2"} {
		pr := pullSnapshot(h, pullBranch(f, id))
		run := runsAt(f.runs(id), "merge")[0]
		var result mergeResult
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		if result.New != pr.MergeCommit.OID || result.ExpectedOld != f.parents(result.New)[0] || f.task(id).MergedCommit != result.New {
			t.Fatal(run, f.task(id))
		}
	}
	for _, call := range f.calls("PushCommit") {
		if strings.HasSuffix(call, " main]") {
			t.Fatal("main 직접 push", call)
		}
	}
}
func casePullBehind(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	f.tick()
	w := pullWait(t, f, c)
	branch := pullBranch(f, "t1")
	first := pullSnapshot(h, branch).HeadRefOid
	moved := pullCommitFor(f, f.base, "other.txt")
	f.git.(*fakeGit).moveRemote("main", moved)
	h.mu.Lock()
	h.pulls["main:"+branch][0].MergeStateStatus = "BEHIND"
	h.pulls["other:"+branch] = []gitops.Pull{{Number: 99, State: "OPEN"}}
	h.pulls["main:"+branch] = append(h.pulls["main:"+branch], gitops.Pull{Number: 98, State: "OPEN", IsCrossRepository: true})
	h.onList = func(b string) {
		if len(h.autos) > 1 {
			h.pulls["main:"+b][0].MergeStateStatus = ""
		}
	}
	h.mu.Unlock()
	close(w)
	w = pullWait(t, f, c)
	pr := pullSnapshot(h, branch)
	included, err := f.git.IsAncestor(f.ctx, first, pr.HeadRefOid)
	if err != nil || !included || first == pr.HeadRefOid || h.created != 1 || len(runsAt(f.runs("t1"), "gate")) != 2 {
		t.Fatal(pr, err, h.created, f.runs("t1"))
	}
	next := landPull(f, h, branch, moved, pr.HeadRefOid, false)
	close(w)
	f.done()
	assertPublishedRange(t, f, moved, next)
}
func casePullRestart(t *testing.T) {
	f, _ := autoLineFixture(t, 86, 0)
	f, h, c := attachPullFixture(f)
	f.tick()
	pullWait(t, f, c)
	v := lastPullIntent(t, f)
	if v.Code == "" || v.Code == v.Commit {
		t.Fatal("Budget을 뺀 코드 commit 누락", v)
	}
	gates := len(runsAt(f.runs("t1"), "gate"))
	h.onDisable = func() {
		runs := runsAt(f.runs("t1"), "merge")
		if runs[len(runs)-1].Status != "running" {
			t.Error("결과 기록 뒤 auto-merge 끄기")
		}
	}
	cancelPull(f)
	if h.disabled != 1 || pullSnapshot(h, v.Pull.Branch).AutoMergeRequest != nil {
		t.Fatal("취소 뒤 auto-merge 유지")
	}
	prior, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || prior.budgetCodeCommit != v.Code {
		t.Fatal("코드 commit 복원 실패", prior, err)
	}
	f.e = New(f.deps)
	f.tick()
	w := pullWait(t, f, c)
	if len(runsAt(f.runs("t1"), "gate")) != gates || len(h.autos) != 2 || lastPullIntent(t, f).Code != v.Code {
		t.Fatal("재진입에서 병합/gate 반복", f.runs("t1"), h.autos)
	}
	next := landPull(f, h, v.Pull.Branch, f.base, v.Commit, false)
	close(w)
	f.done()
	assertPublishedRange(t, f, f.base, next)
}
func casePullSquash(t *testing.T) {
	for _, mode := range []string{"squash", "added", "remote_added", "fetch_error"} {
		t.Run(mode, func(t *testing.T) {
			f, h, c := newPullFixture(t, oneTask())
			f.tick()
			pullWait(t, f, c)
			v := lastPullIntent(t, f)
			h.disableErr = errors.New("프로세스 종료 중 끄기 실패")
			cancelPull(f)
			pullUnknown(t, f)
			h.disableErr = nil
			head := v.Commit
			if mode != "squash" {
				head = pullCommitFor(f, head, "human.txt")
			}
			next := landPull(f, h, v.Pull.Branch, f.base, head, true)
			if mode == "remote_added" || mode == "fetch_error" {
				g := f.git.(*fakeGit)
				g.state.mu.Lock()
				g.state.remoteCommits[head] = g.state.commits[head]
				delete(g.state.commits, head)
				g.state.remote[fmt.Sprintf("refs/pull/%d/head", pullSnapshot(h, v.Pull.Branch).Number)] = head
				g.state.mu.Unlock()
			}
			f.e = New(f.deps)
			if mode == "fetch_error" {
				f.e.deps.Git = pullHeadErrorGit{Git: f.git}
			}
			if mode == "fetch_error" {
				f.tick()
				f.waitJobs()
				pullUnknown(t, f)
				return
			}
			f.done()
			assertPublishedRange(t, f, f.base, next)
			if mode != "squash" {
				requireText(t, f.log.String(), head)
				runs := runsAt(f.runs("t1"), "merge")
				events, err := f.db.Events(f.ctx, runs[len(runs)-1].ID)
				if err != nil {
					t.Fatal(err)
				}
				data, err := json.Marshal(events)
				if err != nil {
					t.Fatal(err)
				}
				requireText(t, string(data), "pull_added_commits", head)
			}
			if mode == "remote_added" && len(f.calls("FetchPullHead")) == 0 {
				t.Fatal("원격 PR head를 받지 않음")
			}
		})
	}
}

type pullHeadErrorGit struct{ Git }

func (g pullHeadErrorGit) FetchPullHead(context.Context, string, int) error {
	return errors.New("PR head 조회 실패")
}

func casePullIntentKind(t *testing.T) {
	for _, mode := range []string{"push_to_pr", "pr_to_push", "repo_changed"} {
		t.Run(mode, func(t *testing.T) {
			f, h, c := newPullFixture(t, oneTask())
			if mode == "push_to_pr" {
				f.e.deps.Pulls = nil
				f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, r, n, b string) error {
					if err := f.git.PushCommit(ctx, r, n, b); err != nil {
						return err
					}
					execGoal(t, f, `CREATE TRIGGER deny_pull_result BEFORE UPDATE ON runs WHEN OLD.stage='merge' BEGIN SELECT RAISE(FAIL,'result denied'); END`)
					return nil
				}}
				f.tick()
				f.waitJobs()
				execGoal(t, f, "DROP TRIGGER deny_pull_result")
				f.e = New(f.deps)
				f.done()
				if h.created != 0 || len(h.autos) != 0 {
					t.Fatal("직접 게시 의도에 gh 호출")
				}
				return
			}
			f.tick()
			pullWait(t, f, c)
			cancelPull(f)
			h.mu.Lock()
			h.onList = func(string) { t.Error("대상 불일치에 gh 호출") }
			h.mu.Unlock()
			if mode == "pr_to_push" {
				f.deps.Pulls = nil
			} else {
				h.repo = "github.com/another/repo"
			}
			f.e = New(f.deps)
			f.tick()
			f.waitJobs()
			pullUnknown(t, f)
		})
	}
}
func casePullStop(t *testing.T) {
	for _, mode := range []string{"paused", "merged", "missing_main", "disable_error"} {
		t.Run(mode, func(t *testing.T) {
			f, h, c := newPullFixture(t, oneTask())
			activateExecution(t, f)
			selectExecution(t, f, "project", "start", "")
			f.tick()
			pullWait(t, f, c)
			v := lastPullIntent(t, f)
			if mode == "disable_error" {
				h.disableErr = errors.New("denied")
			}
			if mode == "merged" {
				h.onDisable = func() { landPull(f, h, v.Pull.Branch, f.base, v.Commit, true) }
			}
			if mode == "missing_main" {
				landPull(f, h, v.Pull.Branch, f.base, v.Commit, true)
				f.git.(*fakeGit).moveRemote("main", f.base)
			}
			selectExecution(t, f, "task", "stop", "g1/t1")
			f.tick()
			f.waitJobs()
			err := f.e.Tick(f.ctx)
			if mode == "disable_error" || mode == "missing_main" {
				if err == nil || f.task("t1").Status != graph.Running {
					t.Fatal(err, f.task("t1"))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := graph.Paused
			if mode == "merged" {
				want = graph.Done
			}
			if f.task("t1").Status != want || pullSnapshot(h, v.Pull.Branch).AutoMergeRequest != nil {
				t.Fatal(f.task("t1"))
			}
		})
	}
}
func casePullRaced(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	f.tick()
	w := pullWait(t, f, c)
	v := lastPullIntent(t, f)
	f.git.(*fakeGit).moveRemote("main", pullCommitFor(f, f.base, "other.txt"))
	h.mu.Lock()
	h.pulls["main:"+v.Pull.Branch][0].MergeStateStatus = "BEHIND"
	h.mu.Unlock()
	f.e.deps.Git = publicationGit{Git: f.git, push: func(context.Context, string, string, string) error { return errors.New("non-fast-forward") }}
	close(w)
	f.waitJobs()
	run := runsAt(f.runs("t1"), "merge")[0]
	if run.Failure != graph.MergeRaced || h.disabled != 1 || pullSnapshot(h, v.Pull.Branch).AutoMergeRequest != nil {
		t.Fatal(run, h.disabled)
	}
}
func casePullRepublishRace(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	f.tick()
	w := pullWait(t, f, c)
	v := lastPullIntent(t, f)
	head := pullCommitFor(f, v.Commit, "human.txt")
	g := f.git.(*fakeGit)
	g.moveRemote(v.Pull.Branch, head)
	calls := 0
	h.mu.Lock()
	h.onList = func(branch string) {
		calls++
		if calls == 4 {
			g.state.mu.Lock()
			next := g.state.commit([]string{f.base}, g.state.commits[head].files)
			g.state.remote["main"] = next
			g.state.mu.Unlock()
			pr := &h.pulls["main:"+branch][0]
			pr.State = "MERGED"
			pr.HeadRefOid = head
			pr.MergeCommit = &struct{ OID string }{next}
			pr.AutoMergeRequest = nil
		}
	}
	h.mu.Unlock()
	close(w)
	f.done()
	if h.created != 1 {
		t.Fatal("경합 뒤 새 PR 생성", h.created)
	}
}
func casePullOpenAuto(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			f, h, c := newPullFixture(t, oneTask())
			f.tick()
			w := pullWait(t, f, c)
			v := lastPullIntent(t, f)
			landPull(f, h, v.Pull.Branch, f.base, v.Commit, true)
			h.mu.Lock()
			h.pulls["main:"+v.Pull.Branch] = append(h.pulls["main:"+v.Pull.Branch], gitops.Pull{Number: 90, State: "OPEN", HeadRefOid: v.Commit, AutoMergeRequest: &struct{}{}})
			if fail {
				h.disableErr = errors.New("denied")
			}
			h.mu.Unlock()
			close(w)
			if fail {
				pullWait(t, f, c)
				cancelPull(f)
				pullUnknown(t, f)
				return
			}
			f.done()
			if h.disabled != 1 {
				t.Fatal("열린 PR auto-merge를 끄지 않고 완료")
			}
		})
	}
}
func casePullIncomplete(t *testing.T) {
	for _, phase := range []string{"open", "leave", "stop"} {
		t.Run(phase, func(t *testing.T) {
			f, h, c := newPullFixture(t, oneTask())
			if phase == "stop" {
				activateExecution(t, f)
				selectExecution(t, f, "project", "start", "")
			}
			if phase == "open" {
				h.incomplete = true
			}
			f.tick()
			if phase != "open" {
				pullWait(t, f, c)
				h.mu.Lock()
				h.incomplete = true
				h.mu.Unlock()
			}
			if phase == "stop" {
				selectExecution(t, f, "task", "stop", "g1/t1")
				f.tick()
				f.waitJobs()
				if err := f.e.Tick(f.ctx); err == nil {
					t.Fatal("잘린 목록으로 정지 완료")
				}
				pullUnknown(t, f)
				return
			}
			if phase == "open" {
				f.waitJobs()
			} else {
				cancelPull(f)
			}
			pullUnknown(t, f)
			want := 1
			if phase == "open" {
				want = 0
			}
			if h.created != want {
				t.Fatal("잘린 목록으로 새 PR 생성", h.created)
			}
			f.e = New(f.deps)
			f.tick()
			f.waitJobs()
			pullUnknown(t, f)
		})
	}
}

func casePullPriorAttempt(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	branch := pullBranch(f, "t1")
	h.pulls["main:"+branch] = []gitops.Pull{{Number: 100, State: "MERGED", HeadRefOid: f.base, MergeCommit: &struct{ OID string }{f.base}}}
	f.tick()
	w := pullWait(t, f, c)
	if f.task("t1").Status != graph.Running || h.created != 1 {
		t.Fatal("이전 attempt의 PR을 게시로 판정", f.task("t1"))
	}
	h.mu.Lock()
	prs := h.pulls["main:"+branch]
	prs[0], prs[1] = prs[1], prs[0]
	head := prs[0].HeadRefOid
	h.mu.Unlock()
	landPull(f, h, branch, f.base, head, false)
	close(w)
	f.done()
}

func casePullQueryError(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	f.tick()
	w := pullWait(t, f, c)
	v := lastPullIntent(t, f)
	calls := 0
	entered, allow := make(chan struct{}), make(chan struct{})
	f.e.deps.Git = publicationGit{Git: f.git, fetch: func(ctx context.Context, _, _ string) (gitops.CommandResult, error) {
		select {
		case entered <- struct{}{}:
		case <-ctx.Done():
			return gitops.CommandResult{}, ctx.Err()
		}
		select {
		case <-allow:
		case <-ctx.Done():
			return gitops.CommandResult{}, ctx.Err()
		}
		calls++
		return gitops.CommandResult{}, fmt.Errorf("조회 실패 %d", calls)
	}}
	for i := 0; i < 2; i++ {
		close(w)
		awaitSignal(t, f.waitCtx, entered)
		if f.e.mergeMu.TryLock() {
			f.e.unlockMerge()
		} else {
			t.Error("PR 네트워크 확인 중 merge 잠금 점유")
		}
		allow <- struct{}{}
		w = pullWait(t, f, c)
	}
	if strings.Count(f.log.String(), "PR 착륙 조회 실패") != 1 || f.task("t1").Status != graph.Running {
		t.Fatal(f.log.String(), f.task("t1"))
	}
	f.e.deps.Git = f.git
	landPull(f, h, v.Pull.Branch, f.base, v.Commit, false)
	close(w)
	f.done()
}

func casePullWriteError(t *testing.T) {
	for _, operation := range []string{"create", "auto"} {
		t.Run(operation, func(t *testing.T) {
			f, h, _ := newPullFixture(t, oneTask())
			if operation == "create" {
				h.createErr = errors.New("저장소 거부")
			} else {
				h.autoErr = errors.New("저장소 거부")
			}
			f.tick()
			f.waitJobs()
			run := runsAt(f.runs("t1"), "merge")[0]
			if run.Failure != graph.InternalError || run.Status != "failed" {
				t.Fatal("gh 쓰기 오류가 성공 또는 대기로 처리됨", run)
			}
			if operation == "auto" && (h.disabled != 1 || pullSnapshot(h, pullBranch(f, "t1")).AutoMergeRequest != nil) {
				t.Fatal("쓰기 실패 뒤 auto-merge 유지")
			}
			events, err := f.db.Events(f.ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			want := "gh pr create"
			if operation == "auto" {
				want = "--auto"
			}
			for _, event := range events {
				var note struct {
					GH []gitops.CommandResult `json:"gh"`
				}
				if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
					t.Fatal(err)
				}
				for _, command := range note.GH {
					found = found || (command.ExitCode == 1 && strings.Contains(strings.Join(command.Argv, " "), want))
				}
			}
			if !found {
				t.Fatal("실패한 gh 호출 원문 note 누락", events)
			}
		})
	}
}

func casePullResultError(t *testing.T) {
	f, h, c := newPullFixture(t, oneTask())
	f.tick()
	w := pullWait(t, f, c)
	v := lastPullIntent(t, f)
	next := landPull(f, h, v.Pull.Branch, f.base, v.Commit, false)
	execGoal(t, f, `CREATE TRIGGER deny_pull_success BEFORE UPDATE ON runs WHEN OLD.stage='merge' AND NEW.status='succeeded' BEGIN SELECT RAISE(FAIL,'result denied'); END`)
	close(w)
	f.waitJobs()
	pullUnknown(t, f)
	execGoal(t, f, "DROP TRIGGER deny_pull_success")
	f.e = New(f.deps)
	f.done()
	assertPublishedRange(t, f, f.base, next)
	if h.created != 1 || len(h.autos) != 1 {
		t.Fatal("결과 저장 실패 뒤 재게시", h.created, h.autos)
	}
}

func casePullUnchanged(t *testing.T) {
	f, h, _ := newPullFixture(t, []graph.Task{{ID: "goal-review", Touches: []string{"t1.txt"}}})
	h.createErr = errors.New("no commits between base and head")
	setGoalFindings(f)
	f.provider.set("goal-review/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "지적을 검증해 거절함", "tests_run": []string{"fixture"}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "실제 동작을 확인함"}}})), nil
	})
	f.until(func() bool { s := f.task("goal-review").Status; return s == graph.Done || s == graph.Blocked })
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != f.base || f.provider.count("goal-review/reviewer") != 2 {
		t.Fatal(task, runs)
	}
	var result mergeResult
	merges := runsAt(runs, "merge")
	if len(merges) != 1 || json.Unmarshal([]byte(merges[0].Result), &result) != nil || result.ExpectedOld != f.base || result.New != f.base {
		t.Fatal(merges)
	}
	if len(f.calls("PushCommit")) != 0 || h.created != 0 || len(h.autos) != 0 {
		t.Fatal("무변경 후보를 PR로 게시함")
	}
}

func casePullUnchangedIntent(t *testing.T) {
	for _, mode := range []string{"disabled", "disable_error", "merged"} {
		t.Run(mode, func(t *testing.T) {
			f, h, a := seedPullIntent(t)
			want := a.candidate
			if mode == "disable_error" {
				h.disableErr = errors.New("denied")
			}
			if mode == "merged" {
				h.onDisable = func() { want = landPull(f, h, a.branch, a.candidate, a.candidate, true) }
			}
			err := f.e.stage(f.ctx, a, "merge", func() error {
				if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"merge_validated": a.validated[0]}); err != nil {
					return err
				}
				return f.e.merge(f.ctx, a)
			})
			if mode == "disable_error" {
				if err == nil {
					t.Fatal("꺼짐 확인 없이 무변경 완료")
				}
				if out := f.e.fail(f.ctx, a, err); out.err != nil {
					t.Fatal(out.err)
				}
				pullUnknown(t, f)
				return
			}
			result := a.result.(*mergeResult)
			if err != nil || a.merged != want || result.New != want || result.ExpectedOld != a.candidate || h.disabled != 1 || h.created != 0 || len(h.autos) != 0 {
				t.Fatal(err, result, h.disabled)
			}
		})
	}
}

func casePullRerunLimit(t *testing.T) {
	command := goPackageFailure("FAIL\texample.org/project/other\t0.100s\n", "")
	f, g := newMergedCheck(t, command, "changed/file.go")
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	g.failures = map[int]gate.CommandResult{1: command, 3: command, 4: command}
	f, h, c := attachPullFixture(f)
	f.tick()
	w := pullWait(t, f, c)
	v := lastPullIntent(t, f)
	moved := pullCommitFor(f, f.base, "other-one.txt")
	f.git.(*fakeGit).moveRemote("main", moved)
	h.mu.Lock()
	h.pulls["main:"+v.Pull.Branch][0].MergeStateStatus = "BEHIND"
	h.onList = func(b string) {
		if len(h.autos) == 2 {
			h.pulls["main:"+b][0].MergeStateStatus = ""
		}
	}
	h.mu.Unlock()
	close(w)
	w = pullWait(t, f, c)
	if len(g.trees) != 2 || len(h.autos) != 2 {
		t.Fatal("첫 재게시의 gate 재실행 실패", g.trees, h.autos)
	}
	moved = pullCommitFor(f, moved, "other-two.txt")
	f.git.(*fakeGit).moveRemote("main", moved)
	h.mu.Lock()
	h.onList = nil
	h.pulls["main:"+v.Pull.Branch][0].MergeStateStatus = "BEHIND"
	h.mu.Unlock()
	close(w)
	f.waitJobs()
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 1 || merges[0].Failure != graph.MergedGateFailed || len(g.trees) != 3 || len(mergedNotes(t, f, merges[0])) != 1 || h.disabled != 1 || pullSnapshot(h, v.Pull.Branch).AutoMergeRequest != nil {
		t.Fatal("같은 merge run에서 재실행 한도 초기화", merges, g.trees)
	}
}

func seedPullIntent(t *testing.T) (*fixture, *pullHost, *attemptState) {
	f, h, _ := newPullFixture(t, oneTask())
	a := seedMergeReady(t, f)
	f.moveMain(a.candidate)
	if err := f.git.PushCommit(f.ctx, "fixture", a.candidate, a.branch); err != nil {
		t.Fatal(err)
	}
	a.validated = []mergeValidated{{Head: a.base, Commit: a.candidate, Code: a.candidate, Pull: &pullIntent{Repo: h.repo, Base: "main", Branch: a.branch}}}
	h.pulls["main:"+a.branch] = []gitops.Pull{{Number: 1, State: "OPEN", HeadRefOid: a.candidate, AutoMergeRequest: &struct{}{}}}
	return f, h, a
}

func casePullStoppedSuccess(t *testing.T) {
	for _, mode := range []string{"disabled", "enabled", "disable_error"} {
		t.Run(mode, func(t *testing.T) {
			f, h, a := seedPullIntent(t)
			activateExecution(t, f)
			selectExecution(t, f, "project", "start", "")
			if err := f.e.stage(f.ctx, a, "merge", func() error {
				if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"merge_validated": a.validated[0]}); err != nil {
					return err
				}
				return f.e.merge(f.ctx, a)
			}); err != nil {
				t.Fatal(err)
			}
			if f.task("t1").Status != graph.Running || runsAt(f.runs("t1"), "merge")[0].Status != "succeeded" {
				t.Fatal("Task 전이 전 성공 저장 입력이 아님")
			}
			selectExecution(t, f, "project", "stop", "")
			if mode != "disabled" {
				h.pulls["main:"+a.branch][0].AutoMergeRequest = &struct{}{}
			}
			if mode == "disable_error" {
				h.disableErr = errors.New("denied")
			}
			f.e = New(f.deps)
			err := f.e.Tick(f.ctx)
			if mode == "disable_error" {
				if err == nil || f.task("t1").Status != graph.Running {
					t.Fatal("성공 결과가 PR 안전 확인 오류를 우회함", err, f.task("t1"))
				}
				h.disableErr = nil
				err = f.e.Tick(f.ctx)
			}
			if err != nil {
				t.Fatal(err)
			}
			assertPublishedRange(t, f, a.candidate, a.candidate)
			pr := pullSnapshot(h, a.branch)
			if pr.State != "OPEN" || pr.AutoMergeRequest != nil || len(runsAt(f.runs("t1"), "merge")) != 1 || h.created != 0 || len(h.autos) != 0 {
				t.Fatal("성공 기록을 다시 게시하거나 PR 안전 확인을 생략함", pr)
			}
		})
	}
}

var _ Pulls = (*pullHost)(nil)
