package engine

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/gitops"
	"os"
	"strings"
	"sync"
)

type testHosting struct {
	mu         sync.Mutex
	f          *fixture
	calls      []string
	bodies     []string
	closeTexts []string
	titles     []string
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

func (h *testHosting) CreateIssue(_ context.Context, title string, path string) (int, string, []gitops.CommandResult, error) {
	h.mu.Lock()
	h.titles = append(h.titles, title)
	h.mu.Unlock()
	rec, err := h.record("issue", path)
	return 9, "https://example.test/issues/9", rec, err
}

func (h *testHosting) EditIssue(_ context.Context, _ int, path string) ([]gitops.CommandResult, error) {
	return h.record("edit", path)
}

func (h *testHosting) CommentIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	records, err := h.record("comment", path)
	if err == nil {
		records[0].Argv = []string{"gh", "issue", "comment", fmt.Sprint(n), "--body-file", path}
	}
	return records, err
}

func (h *testHosting) CloseIssue(_ context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	h.closeTexts = append(h.closeTexts, comment)
	h.mu.Unlock()
	records, err := h.record("close", "")
	records[0].Argv = []string{"gh", "issue", "close", fmt.Sprint(n), "--comment", comment}
	return records, err
}

func (h *testHosting) snapshot() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.calls, ","), strings.Join(h.bodies, "\n")
}
