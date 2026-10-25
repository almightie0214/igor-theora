package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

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
	checks     []gitops.PullCheck
	checksErr  error
	logErr     error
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
		return 0, "", []gitops.CommandResult{{Argv: []string{"gh", "pr", "create"}, ExitCode: 1, Stderr: h.createErr.Error()}}, h.createErr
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
	exit, stderr := 0, ""
	if h.autoErr != nil {
		exit, stderr = 1, h.autoErr.Error()
	}
	return []gitops.CommandResult{{Argv: []string{"gh", "pr", "merge", fmt.Sprint(n), "--auto", "--match-head-commit", head}, ExitCode: exit, Stderr: stderr}}, h.autoErr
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
func (h *pullHost) RequiredChecks(_ context.Context, n int) ([]gitops.PullCheck, []gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	data, _ := json.Marshal(h.checks)
	return append([]gitops.PullCheck(nil), h.checks...), []gitops.CommandResult{{Argv: []string{"gh", "pr", "checks", fmt.Sprint(n), "--required", "--json", "name,bucket,link"}, ExitCode: 8, Stdout: string(data)}}, h.checksErr
}
func (h *pullHost) FailedLog(_ context.Context, id int) (string, bool, []gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	exit, stderr := 0, ""
	if h.logErr != nil {
		exit, stderr = 1, h.logErr.Error()
	}
	return "action failure details", true, []gitops.CommandResult{{Argv: []string{"gh", "run", "view", fmt.Sprint(id), "--log-failed"}, ExitCode: exit, Stdout: "action failure details", Stderr: stderr}}, h.logErr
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
	for i := range prs {
		if prs[i].State == "OPEN" {
			prs[i].State, prs[i].HeadRefOid, prs[i].AutoMergeRequest = "MERGED", prHead, nil
			prs[i].MergeCommit = &struct{ OID string }{next}
			break
		}
	}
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
func cancelPull(f *fixture) {
	for _, j := range f.e.active {
		j.cancel()
	}
	f.waitJobs()
}

var _ Pulls = (*pullHost)(nil)
