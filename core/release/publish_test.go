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

type publicationHosting struct {
	t                             *testing.T
	base, head, card              string
	creates, lists, issues, ready int
	number                        int
	draft                         bool
	listErr                       error
	afterCreate                   func()
}

func (h *publicationHosting) OpenPR(_ context.Context, base, head string) (int, string, bool, bool, []gitops.CommandResult, error) {
	h.lists++
	if base != "main" || head != "goal/g" {
		h.t.Fatalf("lookup base/head = %s/%s", base, head)
	}
	if h.listErr != nil {
		return 0, "", false, false, nil, h.listErr
	}
	found := h.number != 0 && h.base == base && h.head == head
	return h.number, "https://example.test/pull/7", h.draft, found, nil, nil
}

func (h *publicationHosting) CreatePR(_ context.Context, base, head, title, path string) (int, string, []gitops.CommandResult, error) {
	h.creates++
	if h.number != 0 {
		return 0, "", nil, errors.New("PR already exists")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", nil, err
	}
	if title != "Goal title" {
		h.t.Fatalf("PR title = %q", title)
	}
	h.base, h.head, h.card = base, head, string(data)
	h.number, h.draft = 7, true
	if h.afterCreate != nil {
		h.afterCreate()
	}
	return 7, "https://example.test/pull/7", nil, nil
}

func (h *publicationHosting) CreateIssue(_ context.Context, _ string, path string) (int, string, []gitops.CommandResult, error) {
	h.issues++
	_, err := os.ReadFile(path)
	return 9, "https://example.test/issues/9", nil, err
}
func (h *publicationHosting) PRState(_ context.Context, n int) (string, []gitops.CommandResult, error) {
	if n != h.number {
		h.t.Fatalf("PR state number = %d", n)
	}
	return "MERGED", nil, nil
}
func (h *publicationHosting) CommentPR(_ context.Context, n int, path string) ([]gitops.CommandResult, error) {
	if n != h.number {
		h.t.Fatalf("comment number = %d", n)
	}
	_, err := os.ReadFile(path)
	return nil, err
}
func (h *publicationHosting) PRHead(context.Context, int) (string, []gitops.CommandResult, error) {
	return "", nil, errors.New("unexpected PRHead")
}
func (h *publicationHosting) ReadyPR(_ context.Context, n int) ([]gitops.CommandResult, error) {
	if n != h.number {
		h.t.Fatalf("ready number = %d", n)
	}
	h.ready++
	h.draft = false
	return nil, nil
}
func (h *publicationHosting) MergePR(context.Context, int, string) (string, []gitops.CommandResult, error) {
	return "", nil, errors.New("landing must use ff push")
}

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
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal title", Summary: "Summary", Spec: "Specification"}, []graph.Task{{GoalID: "g", ID: "t", Title: "Task title", Spec: "Task spec", Status: graph.ReadyStatus}}, nil); err != nil {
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

func interruptPublication(t *testing.T, rn *Runner, h *publicationHosting) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// GitHub accepts CreatePR, then cancellation interrupts the local save.
	h.afterCreate = cancel
	goal, err := rn.Store.Goal(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	if err := rn.publishGoal(ctx, &goal); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interrupted save, got %v", err)
	}
	ctx = context.Background()
	goal, err = rn.Store.Goal(ctx, "g")
	if err != nil || goal.PR != 0 || goal.Issue != 9 || h.creates != 1 || h.number != 7 {
		t.Fatalf("interrupted publication: goal=%+v creates=%d number=%d err=%v", goal, h.creates, h.number, err)
	}
}

func TestPublishFindsExistingPRAfterInterruptedSave(t *testing.T) {
	rn, h, remote, head := newPublication(t)
	interruptPublication(t, rn, h)
	ctx := context.Background()
	// A new Runner has no in-memory publication state to rely on.
	next := *rn
	next.Host = &publicationHost{repo: rn.Git.(*gitops.Repo), rn: &next}
	next.Publish(ctx)
	goal, err := next.Store.Goal(ctx, "g")
	if err != nil || goal.PR != 7 || h.creates != 1 || h.issues != 1 || h.lists != 2 {
		t.Fatalf("second publication: goal=%+v creates=%d issues=%d lists=%d err=%v", goal, h.creates, h.issues, h.lists, err)
	}
	checkPublicationLanding(t, &next, h, remote, head)
}

func checkPublicationLanding(t *testing.T, next *Runner, h *publicationHosting, remote, head string) {
	ctx := context.Background()
	target, ok, err := next.Next(ctx, false)
	if err != nil || !ok || target.Head != head {
		t.Fatalf("landing selection: %+v %v %v", target, ok, err)
	}
	if err := next.Release(ctx, target, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	goal, err := next.Store.Goal(ctx, "g")
	if err != nil || goal.LandedCommit != head || goal.PR != 7 {
		t.Fatalf("landing: %+v %v", goal, err)
	}
	if got := publicationCommand(t, remote, "rev-parse", "main"); got != head {
		t.Fatalf("remote main = %s, want %s", got, head)
	}
	host := next.Host.(*publicationHost)
	if h.creates != 1 || h.ready != 1 || host.gates != 1 || host.reviews != 1 {
		t.Fatalf("landing calls: creates=%d ready=%d gate=%d review=%d", h.creates, h.ready, host.gates, host.reviews)
	}
}

func TestPublishCreatesPRWhenNoneOpen(t *testing.T) {
	rn, h, _, _ := newPublication(t)
	rn.Publish(context.Background())
	goal, err := rn.Store.Goal(context.Background(), "g")
	if err != nil || goal.PR != 7 || goal.Issue != 9 || h.creates != 1 || h.lists != 1 || !h.draft {
		t.Fatalf("publication: %+v creates=%d lists=%d draft=%v err=%v", goal, h.creates, h.lists, h.draft, err)
	}
	if h.base != "main" || h.head != "goal/g" {
		t.Fatalf("PR base/head = %s/%s", h.base, h.head)
	}
	for _, text := range []string{"Closes #9", "Summary", "Specification", "t: Task title"} {
		if !strings.Contains(h.card, text) {
			t.Fatalf("PR body missing %q: %s", text, h.card)
		}
	}
	rn.Publish(context.Background())
	if h.creates != 1 || h.issues != 1 || h.lists != 1 {
		t.Fatalf("repeated publication: %+v", h)
	}
}

func TestPublishStopsWhenPRLookupFails(t *testing.T) {
	rn, h, _, _ := newPublication(t)
	h.listErr = errors.New("hosting unavailable")
	goal, err := rn.Store.Goal(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	if err := rn.publishGoal(context.Background(), &goal); !errors.Is(err, h.listErr) {
		t.Fatalf("lookup error = %v", err)
	}
	stored, err := rn.Store.Goal(context.Background(), "g")
	if err != nil || stored.PR != 0 || h.creates != 0 || h.lists != 1 {
		t.Fatalf("failed lookup created PR: %+v creates=%d lists=%d err=%v", stored, h.creates, h.lists, err)
	}
}
