package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

type testHosting struct {
	mu     sync.Mutex
	f      *fixture
	calls  []string
	bodies []string
}

func (h *testHosting) record(name, path string) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, name)
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		h.bodies = append(h.bodies, string(data))
	}
	return []gitops.CommandResult{{Argv: []string{"gh", "issue", name}, Stdout: "fixture stdout", Stderr: "fixture stderr"}}, nil
}

func (h *testHosting) CreateIssue(_ context.Context, _ string, path string) (int, string, []gitops.CommandResult, error) {
	rec, err := h.record("issue", path)
	return 9, "https://example.test/issues/9", rec, err
}
func (h *testHosting) EditIssue(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	return nil, nil
}
func (h *testHosting) CommentIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	records, err := h.record("comment", path)
	if err == nil {
		records[0].Argv = []string{"gh", "issue", "comment", fmt.Sprint(n), "--body-file", path}
	}
	return records, err
}
func (h *testHosting) CloseIssue(_ context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	records, err := h.record("close", "")
	records[0].Argv = []string{"gh", "issue", "close", fmt.Sprint(n), "--comment", comment}
	return records, err
}

func (h *testHosting) snapshot() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.calls, ","), strings.Join(h.bodies, "\n")
}

// Retained landing tests start from an old-flow Goal ref, not a new Task.
func prepareRelease(f *fixture) {
	f.done()
	f.until(func() bool { return len(f.e.active) == 0 })
	if f.gitOK("rev-parse", "--verify", "goal/g1") {
		return
	}
	f.gitCmd("branch", "goal/g1", "fixture/main")
	f.gitCmd("reset", "--hard", f.base)
	f.gitCmd("--git-dir="+f.fixtureRemote, "update-ref", "refs/heads/main", f.base)
	f.gitCmd("fetch", "fixture", "main")
	// Landing's old-flow generated corrections still expect Goal snapshots.
	// Simulate those Git responses only in retained worker fixtures; production
	// Task execution never creates or publishes a Goal ref.
	g := landingGit{Git: f.git, f: f}
	f.e.deps.Git = g
	f.deps.Git = g
}

type landingGit struct {
	Git
	f *fixture
}

func (g landingGit) GitRepo() *gitops.Repo { return g.f.git }
func (g landingGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	tasks, err := g.f.db.Tasks(ctx, "g1")
	if err != nil {
		return "", err
	}
	for _, task := range tasks {
		if task.Status != graph.Running && task.Status != graph.ReadyStatus {
			continue
		}
		source, err := g.f.e.taskLand(ctx, task)
		if err != nil {
			return "", err
		}
		if source == nil && task.Status != graph.Running {
			continue
		}
		head, ok, err := g.Git.BranchHead(ctx, "goal/g1")
		if err != nil {
			return "", err
		}
		if ok {
			return head, nil
		}
	}
	return g.Git.RemoteHead(ctx, remote, branch)
}
func (g landingGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	unlocked := g.f.e.mergeMu.TryLock()
	if unlocked {
		g.f.e.mergeMu.Unlock()
		return g.Git.PushCommit(ctx, remote, commit, branch)
	}
	if err := g.Git.PushCommit(ctx, remote, commit, "goal/g1"); err != nil {
		return err
	}
	head, _, err := g.Git.BranchHead(ctx, "goal/g1")
	if err != nil {
		return err
	}
	return g.Git.CasBranch(ctx, "goal/g1", commit, head)
}
func (g landingGit) AdvanceBranch(ctx context.Context, branch, next, old string) (gitops.CommandResult, error) {
	remote, err := g.Git.RemoteHead(ctx, "fixture", branch)
	if err != nil {
		return gitops.CommandResult{}, err
	}
	if next != remote {
		return gitops.CommandResult{}, nil
	}
	return g.Git.AdvanceBranch(ctx, branch, next, old)
}

func enableRelease(f *fixture) *testHosting {
	h := &testHosting{f: f}
	f.e.deps.Hosting = h
	f.deps.Hosting = h
	return h
}
func releaseRuns(f *fixture) []store.Run { return runsAt(f.runs("t1"), "land") }
func waitRelease(f *fixture, count int) store.Run {
	f.until(func() bool { runs := releaseRuns(f); return len(runs) >= count && runs[count-1].Status != "running" })
	f.waitJobs()
	f.e.mu.Lock()
	err := f.e.collectRelease()
	f.e.mu.Unlock()
	if err != nil {
		f.t.Fatal(err)
	}
	run := releaseRuns(f)[count-1]
	if run.Status == "succeeded" && releaseValue(f.t, run).MergedCommit != "" {
		f.tick()
	}
	return run
}
func releaseValue(t *testing.T, run store.Run) release.Result {
	var value release.Result
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		t.Fatal(err)
	}
	return value
}
func assertReleaseTreeGone(t *testing.T, f *fixture) {
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "land")); !os.IsNotExist(err) {
		t.Fatalf("land tree remains: %v", err)
	}
}
