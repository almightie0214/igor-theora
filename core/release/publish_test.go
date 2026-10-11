package release

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type publicationHost struct {
	repo           *gitops.Repo
	rn             *Runner
	gates, reviews int
}

func (h *publicationHost) CanStart() bool { return true }
func (h *publicationHost) PushState(bool) {}
func (h *publicationHost) Sync(context.Context, string, string, string) (string, error) {
	return "", errors.New("unexpected main synchronization")
}
func (h *publicationHost) DeleteBranch(ctx context.Context, remote, goal, commit string) error {
	return h.repo.DeleteGoalBranch(ctx, remote, goal, commit)
}
func (h *publicationHost) RemoveTree(ctx context.Context, path string) error {
	if _, err := os.Stat(path + ".owner"); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return h.repo.RemoveWorktree(ctx, path, "")
}
func (h *publicationHost) Gate(context.Context, *Run) (gate.Report, string, error) {
	h.gates++
	return gate.Report{Passed: true}, "", nil
}
func (h *publicationHost) Review(context.Context, *Run, string) (agent.Review, store.Usage, error) {
	h.reviews++
	return agent.Review{Verdict: "pass"}, store.Usage{}, nil
}
func (h *publicationHost) Finish(ctx context.Context, r *Run, err error) error {
	if err != nil {
		return err
	}
	data, err := json.Marshal(r.Result)
	if err != nil {
		return err
	}
	return h.rn.Store.FinishRun(ctx, r.RunID, "succeeded", "", string(data), r.Usage, h.rn.Clock.Now())
}

func publicationCommand(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newPublication(t *testing.T) (*Runner, *publicationHosting, string, string) {
	dir, remote := t.TempDir(), t.TempDir()
	publicationCommand(t, remote, "init", "--bare")
	publicationCommand(t, dir, "init", "-b", "main")
	publicationCommand(t, dir, "config", "user.name", "Test")
	publicationCommand(t, dir, "config", "user.email", "test@example.test")
	publicationCommand(t, dir, "commit", "--allow-empty", "-m", "Initial")
	publicationCommand(t, dir, "remote", "add", "origin", remote)
	publicationCommand(t, dir, "push", "-u", "origin", "main")
	publicationCommand(t, dir, "checkout", "-b", "goal/g")
	if err := os.WriteFile(filepath.Join(dir, "task.txt"), []byte("done\n"), 0600); err != nil {
		t.Fatal(err)
	}
	publicationCommand(t, dir, "add", "task.txt")
	publicationCommand(t, dir, "commit", "-m", "Task")
	head := publicationCommand(t, dir, "rev-parse", "HEAD")
	publicationCommand(t, dir, "checkout", "main")
	ctx := context.Background()
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	h := &publicationHosting{t: t}
	rn := &Runner{Store: s, Git: repo, Hosting: h, Clock: testClock{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), ProjectPath: dir, Branch: "main"}
	rn.Host = &publicationHost{repo: repo, rn: rn}
	t.Cleanup(func() { rn.Store.Close() })
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal title", Summary: "Summary", Spec: "Specification", Issue: 9}, []graph.Task{{GoalID: "g", ID: "t", Title: "Task title", Spec: "Task spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: head}} {
		ref := graph.TaskRef{GoalID: "g", ID: "t"}
		task, err := s.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, ref, tr, rn.Clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return rn, h, remote, head
}

type publicationHosting struct {
	t      *testing.T
	closes int
	card   string
}

func (h *publicationHosting) CommentIssue(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != 9 {
		h.t.Fatal(n)
	}
	data, err := os.ReadFile(path)
	h.card = string(data)
	return nil, err
}
func (h *publicationHosting) CloseIssue(_ context.Context, n int, comment string) ([]gitops.CommandResult, error) {
	if n != 9 || !strings.HasPrefix(comment, "Merged into main: ") {
		h.t.Fatal(n, comment)
	}
	h.closes++
	return nil, nil
}
