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
