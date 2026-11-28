package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"strings"
	"testing"
	"testing/synctest"
)

type publicationGit struct {
	Git
	push   func(context.Context, string, string, string) error
	fetch  func(context.Context, string, string) (gitops.CommandResult, error)
	remove func(context.Context, string, string) error
}

func (g publicationGit) PushCommit(ctx context.Context, remote, commit, branch string) error {
	if g.push != nil {
		return g.push(ctx, remote, commit, branch)
	}
	return g.Git.PushCommit(ctx, remote, commit, branch)
}

func (g publicationGit) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	if g.fetch != nil {
		return g.fetch(ctx, remote, branch)
	}
	return g.Git.Fetch(ctx, remote, branch)
}

func (g publicationGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	if g.remove != nil {
		return g.remove(ctx, path, branch)
	}
	return g.Git.RemoveWorktree(ctx, path, branch)
}

func caseMergePushAckLost(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "same_run", true: "restart"}[restart], parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			pushes := 0
			next := ""
			unavailable := false
			g := publicationGit{Git: f.git}
			g.push = func(ctx context.Context, remote, commit, branch string) error {
				pushes++
				if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
					return err
				}
				next = commit
				unavailable = restart
				return errors.New("response lost")
			}
			g.fetch = func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
				if unavailable {
					return gitops.CommandResult{}, errors.New("offline")
				}
				return f.git.Fetch(ctx, remote, branch)
			}
			g.remove = func(ctx context.Context, path, branch string) error {
				task, err := f.db.Task(ctx, graph.TaskRef{GoalID: f.goalID, ID: "T-1"})
				if err != nil {
					t.Error(err)
					return err
				}
				if task.Status != graph.Done {
					t.Error("cleanup preceded done")
				}
				return f.git.RemoveWorktree(ctx, path, branch)
			}
			f.e.deps.Git = g
			if restart {
				f.tick()
				f.waitJobs()
				run := runsAt(f.runs("T-1"), "merge")[0]
				if run.Status != "interrupted" || !strings.Contains(run.Result, `"publication_unknown":true`) || f.task("T-1").Status != graph.Running {
					t.Fatal(run, f.task("T-1"))
				}
				f.deps.Git = g
				unavailable = false
				f.e = New(f.deps)
			}
			f.done()
			if pushes != 1 {
				t.Fatal("republished", pushes)
			}
			assertPublishedRange(t, f, f.base, next)
		}))
	}
}

func caseMergeResultWriteFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseMergeResultWriteFailure)
}

func bubblecaseMergeResultWriteFailure(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	var next string
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		next = commit
		return execGoal(t, f, `CREATE TRIGGER deny_merge_result BEFORE UPDATE ON runs WHEN OLD.stage='merge' BEGIN SELECT RAISE(FAIL,'result denied'); END`)
	}}
	f.tick()
	f.waitJobs()
	if f.task("T-1").Status != graph.Running {
		t.Fatal("done without result")
	}
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("worktree removed", err)
	}
	if err := execGoal(t, f, "DROP TRIGGER deny_merge_result"); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	f.done()
	assertPublishedRange(t, f, f.base, next)
	if f.provider.count("T-1/implementer") != 1 {
		t.Fatal("implementation repeated")
	}
}

func assertPublishedRange(t *testing.T, f *fixture, head, next string) {
	task := f.task("T-1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != next {
		t.Fatal(task)
	}
	merges := runsAt(f.runs("T-1"), "merge")
	run := merges[len(merges)-1]
	var value mergeResult
	if json.Unmarshal([]byte(run.Result), &value) != nil || run.Status != "succeeded" || value.ExpectedOld != head || value.New != next {
		t.Fatal(run)
	}
	if f.publishedHead() != next {
		t.Fatal("remote differs")
	}
	path, _ := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("done worktree remains", err)
	}
	count := len(merges)
	f.tick()
	if len(runsAt(f.runs("T-1"), "merge")) != count {
		t.Fatal("done task merged twice")
	}
}
