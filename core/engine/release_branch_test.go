package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type releaseBranchGit struct {
	*pushGit
	order []string
}

func (g *releaseBranchGit) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	g.mu.Lock()
	g.order = append(g.order, "fetch")
	g.mu.Unlock()
	return g.Git.Fetch(ctx, remote, branch)
}

func (g *releaseBranchGit) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	g.mu.Lock()
	g.order = append(g.order, "ancestor")
	g.mu.Unlock()
	return g.Git.IsAncestor(ctx, a, b)
}

func (g *releaseBranchGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	g.mu.Lock()
	g.order = append(g.order, "commit")
	g.mu.Unlock()
	return g.pushGit.PushCommit(ctx, remote, commit, branch)
}

func (g *releaseBranchGit) AddWorktree(ctx context.Context, path, branch, commit string) error {
	if filepath.Base(path) == "release" {
		g.mu.Lock()
		g.order = append(g.order, "gate")
		g.mu.Unlock()
	}
	return g.Git.AddWorktree(ctx, path, branch, commit)
}

func TestE2EReleasePRFromReleaseBranch(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"pass", "nothing", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			h := enableRelease(f)
			g := &releaseBranchGit{pushGit: &pushGit{Git: f.git}}
			if mode == "nothing" {
				f.gitCmd("push", "origin", "refs/heads/goal/g1:release")
			}
			if mode == "rejected" {
				g.commitErr = errors.New("push refused with secret diagnostic")
			}
			f.deps.Git = g
			f.e = New(f.deps)
			g.engine = f.e
			run := waitRelease(f, 1)
			assertBranchRelease(t, f, h, g, run, mode)
		})
	}
}

func assertBranchRelease(t *testing.T, f *fixture, h *testHosting, g *releaseBranchGit, run store.Run, mode string) {
	g.mu.Lock()
	calls := append([]commitPush(nil), g.commitCalls...)
	order := strings.Join(g.order, ",")
	g.mu.Unlock()
	value := releaseValue(t, run)
	if mode == "nothing" {
		if len(calls) != 0 || !value.NothingToRelease {
			t.Fatalf("nothing_to_release: %+v %s", calls, run.Result)
		}
	} else {
		want := []commitPush{{"origin", run.CandidateCommit, "theora-release"}}
		if !reflect.DeepEqual(calls, want) || !strings.HasPrefix(order, "fetch,ancestor,commit") {
			t.Fatalf("push calls=%+v order=%s", calls, order)
		}
		assertCommitPushRecord(t, f, run, mode == "rejected")
	}
	if mode != "pass" {
		assertBranchReleaseSkipped(t, f, h, run, mode)
		return
	}
	if order != "fetch,ancestor,commit,gate,fetch" || run.Status != "succeeded" || value.MergedCommit != run.CandidateCommit {
		t.Fatalf("release: order=%s run=%+v", order, run)
	}
	local := f.gitCmd("rev-parse", "refs/heads/release")
	remote := f.gitCmd("rev-parse", "origin/release")
	if local != remote || local != value.MergedCommit {
		t.Fatalf("post-merge local %s remote %s merged %s", local, remote, value.MergedCommit)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.openHead != "theora-release" || h.createHead != "theora-release" {
		t.Fatalf("PR heads: %s %s", h.openHead, h.createHead)
	}
	if got := f.gitCmd("for-each-ref", "refs/heads/theora-release"); got != "" {
		t.Fatalf("local release head created: %s", got)
	}
}

func assertBranchReleaseSkipped(t *testing.T, f *fixture, h *testHosting, run store.Run, mode string) {
	if calls, _ := h.snapshot(); calls != "" {
		t.Fatal("Hosting ran: " + calls)
	}
	if len(runsAt(f.runs("t1"), "gate")) != 1 {
		t.Fatal("release gate ran")
	}
	if mode == "rejected" && run.Failure != "release_failed" {
		t.Fatal(run)
	}
}

func assertCommitPushRecord(t *testing.T, f *fixture, run store.Run, rejected bool) {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"git", "push", "--", "origin", run.CandidateCommit + ":refs/heads/theora-release"}
	found := 0
	for _, event := range events {
		if event.Kind != "tool_result" {
			continue
		}
		var data struct {
			Argv     []string `json:"argv"`
			ExitCode int      `json:"exit_code"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &data); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(data.Argv, want) {
			continue
		}
		found++
		if strings.Contains(event.Payload, "stdout") || strings.Contains(event.Payload, "stderr") || strings.Contains(event.Payload, "secret") {
			t.Fatal("push diagnostics recorded: " + event.Payload)
		}
		if rejected != (data.ExitCode != 0) {
			t.Fatal("incorrect exit code: " + event.Payload)
		}
	}
	if found != 1 {
		t.Fatalf("push results=%d, want 1", found)
	}
}

func TestReleaseMergesReviewedHeadAfterBranchMoves(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "integration moves", true: "PR moves"}[moved], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			h := enableRelease(f)
			entered, finish := make(chan struct{}), make(chan struct{})
			f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if n > 0 {
					return passReview(), nil
				}
				close(entered)
				select {
				case <-finish:
					return passReview(), nil
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			f.until(func() bool {
				select {
				case <-entered:
					return true
				default:
					return false
				}
			})
			reviewed := f.task("t1").MergedCommit
			newHead := mergeDuringRelease(t, f)
			if newHead == reviewed {
				t.Fatal("other Task did not move integration head")
			}
			if moved {
				f.gitCmd("push", "origin", newHead+":refs/heads/theora-release")
			}
			close(finish)
			run := waitRelease(f, 1)
			value := releaseValue(t, run)
			h.mu.Lock()
			mergeHead := h.mergeHead
			h.mu.Unlock()
			if run.Status != "succeeded" || value.HeadMoved != moved {
				t.Fatalf("release after branch moves: %+v", run)
			}
			if moved {
				if mergeHead != "" || value.MergedCommit != "" {
					t.Fatal("merged changed PR head")
				}
			} else if mergeHead != reviewed || value.MergedCommit != reviewed || run.CandidateCommit != reviewed {
				t.Fatalf("merge head=%s reviewed=%s result=%s", mergeHead, reviewed, run.Result)
			}
		})
	}
}

func mergeDuringRelease(t *testing.T, f *fixture) string {
	task := graph.Task{GoalID: "g1", ID: "t2", Title: "Other", Spec: "Other", Status: graph.Pending, Touches: []string{"t2.txt"}}
	if err := f.db.AddTask(f.ctx, "g1", task); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool {
		got, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t2"})
		return err == nil && got.Status == graph.Done
	})
	got, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t2"})
	if err != nil {
		t.Fatal(err)
	}
	if remote := f.gitCmd("--git-dir="+f.e.deps.Hosting.(*testHosting).remote, "rev-parse", "refs/heads/goal/g1"); remote != got.MergedCommit {
		t.Fatalf("other Task was not pushed: %s, want %s", remote, got.MergedCommit)
	}
	f.gitCmd("merge", "--no-edit", got.MergedCommit)
	return f.gitCmd("rev-parse", "main")
}
