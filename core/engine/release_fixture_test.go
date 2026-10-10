package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

type testHosting struct {
	mu                              sync.Mutex
	f                               *fixture
	remote                          string
	open, draft                     bool
	moved, fail                     string
	calls                           []string
	bodies                          []string
	title                           string
	openHead, createHead, mergeHead string
}

func (h *testHosting) record(name string, path string) ([]gitops.CommandResult, error) {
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
	r := gitops.CommandResult{Argv: []string{"gh", "pr", name}, Stdout: "fixture stdout", Stderr: "fixture stderr"}
	if h.fail == name {
		r.ExitCode = 1
		return []gitops.CommandResult{r}, errors.New("gh failed")
	}
	return []gitops.CommandResult{r}, nil
}
func (h *testHosting) OpenPR(ctx context.Context, base, head string) (int, string, bool, bool, []gitops.CommandResult, error) {
	// PR discovery must see the dedicated remote head, not the integration tip.
	published := h.f.gitCmd("--git-dir="+h.remote, "rev-parse", "refs/heads/"+head)
	integration := h.f.gitCmd("--git-dir="+h.remote, "rev-parse", "refs/heads/main")
	// The dedicated head is published before the PR. It contains the last pushed
	// project branch; task commits now live on a Goal branch, not on that ref.
	contains, err := h.f.git.IsAncestor(ctx, integration, published)
	if err != nil || !contains {
		return 0, "", false, false, nil, errors.New("not published before PR")
	}
	r, err := h.record("list", "")
	h.mu.Lock()
	defer h.mu.Unlock()
	h.openHead = head
	return 7, "https://example.test/pull/7", h.draft, h.open, r, err
}
func (h *testHosting) CreatePR(ctx context.Context, base, head, title, path string) (int, string, []gitops.CommandResult, error) {
	r, err := h.record("create", path)
	h.mu.Lock()
	h.open, h.title, h.createHead = true, title, head
	h.mu.Unlock()
	return 7, "https://example.test/pull/7", r, err
}
func (h *testHosting) CommentPR(ctx context.Context, n int, path string) ([]gitops.CommandResult, error) {
	return h.record("comment", path)
}
func (h *testHosting) PRHead(ctx context.Context, n int) (string, []gitops.CommandResult, error) {
	r, err := h.record("view", "")
	if h.moved != "" {
		return h.moved, r, err
	}
	head := h.f.gitCmd("--git-dir="+h.remote, "rev-parse", "refs/heads/theora-release")
	return head, r, err
}
func (h *testHosting) ReadyPR(ctx context.Context, n int) ([]gitops.CommandResult, error) {
	return h.record("ready", "")
}
func (h *testHosting) MergePR(ctx context.Context, n int, head string) (string, []gitops.CommandResult, error) {
	h.mu.Lock()
	h.mergeHead = head
	h.mu.Unlock()
	r, err := h.record("merge", "")
	if err != nil {
		return "", r, err
	}
	published := h.f.gitCmd("--git-dir="+h.remote, "rev-parse", "refs/heads/theora-release")
	if published != head {
		return "", r, errors.New("PR head differs from expected commit")
	}
	h.f.gitCmd("push", "origin", head+":release")
	return head, r, nil
}
func (h *testHosting) snapshot() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.calls, ","), strings.Join(h.bodies, "\n")
}

// The release runner still consumes project.branch until land-flow replaces it.
// Release tests explicitly bring completed Goal commits into that input branch.
func prepareRelease(f *fixture) {
	hosting := f.e.deps.Hosting
	f.e.deps.Hosting = nil
	f.done()
	f.gitCmd("merge", "--no-edit", "goal/g1")
	f.e.deps.Hosting = hosting
}

func enableRelease(f *fixture) *testHosting {
	remote := f.t.TempDir()
	f.gitCmd("init", "--bare", remote)
	f.gitCmd("remote", "add", "origin", remote)
	f.gitCmd("push", "origin", f.base+":refs/heads/release")
	f.gitCmd("push", "-u", "origin", "main")
	h := &testHosting{f: f, remote: remote}
	f.e.deps.Hosting, f.e.deps.ReleaseBranch = h, "release"
	f.deps.Hosting, f.deps.ReleaseBranch = h, "release"
	return h
}

func releaseRuns(f *fixture) []store.Run { return runsAt(f.runs("t1"), "release") }
func waitRelease(f *fixture, count int) store.Run {
	f.until(func() bool {
		runs := releaseRuns(f)
		return len(runs) >= count && runs[count-1].Status != "running"
	})
	return releaseRuns(f)[count-1]
}
func releaseValue(t *testing.T, run store.Run) release.Result {
	var result release.Result
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func assertReleaseTreeGone(t *testing.T, f *fixture) {
	f.until(func() bool { return f.e.release == nil })
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "release")); !os.IsNotExist(err) {
		t.Fatalf("release tree remains: %v", err)
	}
}
