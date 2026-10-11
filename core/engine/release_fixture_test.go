package engine

import (
	"context"
	"encoding/json"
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
	mu     sync.Mutex
	f      *fixture
	calls  []string
	bodies []string
	draft  bool
	before func()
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
	return []gitops.CommandResult{{Argv: []string{"gh", "pr", name}, Stdout: "fixture stdout", Stderr: "fixture stderr"}}, nil
}
func (h *testHosting) OpenPR(context.Context, string, string) (int, string, bool, bool, []gitops.CommandResult, error) {
	rec, err := h.record("list", "")
	return 7, "https://example.test/pull/7", h.draft, true, rec, err
}
func (h *testHosting) CreatePR(_ context.Context, _, _, _ string, path string) (int, string, []gitops.CommandResult, error) {
	rec, err := h.record("create", path)
	return 7, "https://example.test/pull/7", rec, err
}
func (h *testHosting) CreateIssue(_ context.Context, _ string, path string) (int, string, []gitops.CommandResult, error) {
	rec, err := h.record("issue", path)
	return 9, "https://example.test/issues/9", rec, err
}
func (h *testHosting) EditIssue(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	return nil, nil
}
func (h *testHosting) CommentIssue(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	return nil, nil
}
func (h *testHosting) PRState(context.Context, int) (string, []gitops.CommandResult, error) {
	rec, err := h.record("state", "")
	return "MERGED", rec, err
}
func (h *testHosting) CommentPR(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	return h.record("comment", path)
}
func (h *testHosting) PRHead(context.Context, int) (string, []gitops.CommandResult, error) {
	return "", nil, nil
}
func (h *testHosting) ReadyPR(context.Context, int) ([]gitops.CommandResult, error) {
	return h.record("ready", "")
}
func (h *testHosting) MergePR(context.Context, int, string) (string, []gitops.CommandResult, error) {
	panic("landing must use ff push")
}
func (h *testHosting) snapshot() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.calls, ","), strings.Join(h.bodies, "\n")
}

func prepareRelease(f *fixture) { f.done(); f.until(func() bool { return len(f.e.active) == 0 }) }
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
	return releaseRuns(f)[count-1]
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
