package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const issueSpec = `{"id":"g","title":"Goal","summary":"Summary","spec":"Specification","design":"Design","tasks":[{"id":"t","title":"Task","spec":"work","touches":["core/"]}]}`

func (h *issueHost) CloseIssue(ctx context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	h.closed = append(h.closed, n)
	if h.onClose != nil {
		if err := h.onClose(ctx); err != nil {
			return []gitops.CommandResult{{ExitCode: -1}}, err
		}
	}
	if h.closeFails {
		return []gitops.CommandResult{{ExitCode: 8}}, errors.New("secret close error")
	}
	return []gitops.CommandResult{{ExitCode: 0}}, nil
}

func (h *issueHost) CreateIssue(ctx context.Context, title, file string) (int, string, []gitops.CommandResult, error) {
	h.calls++
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, "", nil, err
	}
	h.bodies = append(h.bodies, string(data))
	if h.onCreate != nil {
		h.onCreate()
	}
	if h.calls <= h.failures {
		return 0, "", []gitops.CommandResult{{ExitCode: 7, Stderr: "secret hosting stderr"}}, errors.New("secret hosting error")
	}
	return 42, "https://github.com/org/repo/issues/42", []gitops.CommandResult{{ExitCode: 0}}, nil
}

func caseGoalAddIssueFailureKeepsGoal(t *testing.T) {
	dir, s, service, h, clock := issueSetup(t)
	h.failures = 5
	code, _, stderr := issueExecute(dir, service, "goal", "add", "goal.json")
	if code != 0 || h.calls != 5 || len(clock.waits) != 4 || strings.Count(stderr, "\n") != 1 {
		t.Fatal(code, stderr, h.calls, clock.waits)
	}
	if !strings.Contains(stderr, "issue not created (exit 7); issue 없이 진행한다. 나중에 `theora goal issue g`로 만든다") || strings.Contains(stderr, "secret") {
		t.Fatal(stderr)
	}
	assertGoalIssue(t, s, 0)
	tasks, err := s.Tasks(context.Background(), "g")
	if err != nil || len(tasks) != 1 || tasks[0].Status != graph.ReadyStatus {
		t.Fatal(tasks, err)
	}
}

func assertGoalIssue(t *testing.T, s *store.Store, n int) {
	goal, err := s.Goal(context.Background(), "g")
	if err != nil || goal.Issue != n {
		t.Fatalf("goal=%+v err=%v want issue %d", goal, err, n)
	}
}

func issueExecute(dir string, service *goalIssues, words ...string) (int, string, string) {
	var out, stderr bytes.Buffer
	code := executeWithIssues(context.Background(), words, dir, &out, &stderr, "127.0.0.1:1", service)
	return code, out.String(), stderr.String()
}

func issueSetup(t *testing.T) (string, *store.Store, *goalIssues, *issueHost, *parentClock) {
	dir, s := projectStore(t)
	writeTestFile(t, filepath.Join(dir, "goal.json"), issueSpec)
	host := &issueHost{}
	clock := &parentClock{}
	return dir, s, &goalIssues{host: host, wait: clock.Wait}, host, clock
}

func testIssues() *goalIssues { return &goalIssues{host: &issueHost{}, wait: (&parentClock{}).Wait} }

type issueHost struct {
	calls      int
	failures   int
	bodies     []string
	closed     []int
	onCreate   func()
	closeFails bool
	onClose    func(context.Context) error
}
