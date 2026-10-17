package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"

	"github.com/almightie0214/igor-theora/core/store"
)

// Faults sit on the response boundary, after the underlying backend has
// changed its remote. Git operations otherwise delegate to that backend.
type publicationGit struct {
	Git
	push   func(context.Context, string, string, string) error
	fetch  func(context.Context, string, string) (gitops.CommandResult, error)
	remove func(context.Context, string, string) error
}

func (g publicationGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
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

func TestE2ETaskMergesIntoMain(t *testing.T) {
	t.Parallel()
	t.Run("local", func(t *testing.T) {
		t.Parallel()
		f := newGitFixture(t, oneTask(), nil)
		f.gitCmd("remote", "remove", "fixture")
		f.done()
		task := f.task("t1")
		if task.Status != graph.Done || f.gitCmd("rev-parse", "refs/theora/main") != task.MergedCommit || f.head() != task.MergedCommit {
			t.Fatal(task)
		}
		if f.e.state.PushFailed != nil || strings.Contains(runsAt(f.runs("t1"), "merge")[0].Result, "push_error") {
			t.Fatal("local merge tried pushing")
		}
	})
	t.Run("local_dirty_and_design", func(t *testing.T) {
		t.Parallel()
		f := newGitFixture(t, oneTask(), nil)
		f.gitCmd("remote", "remove", "fixture")
		updateDesign(t, f, "# Local design\n")
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("base.txt", "candidate\n"), nil
		})
		f.write("base.txt", "operator changes\n")
		f.done()
		task := f.task("t1")
		head := f.gitCmd("rev-parse", "main")
		if head == task.MergedCommit || f.gitCmd("rev-parse", "refs/theora/main") != task.MergedCommit || !strings.Contains(f.log.String(), "local main not advanced") {
			t.Fatal(task, f.log.String())
		}
		data, err := os.ReadFile(filepath.Join(f.dir, "base.txt"))
		if err != nil || string(data) != "operator changes\n" {
			t.Fatal(string(data), err)
		}
		goal, err := f.db.Goal(f.ctx, "g1")
		if err != nil || goal.DesignPublished == "" || !strings.Contains(f.gitCmd("log", "--format=%s", "refs/theora/main"), "Design g1") {
			t.Fatal(goal, err)
		}
		f.gitCmd("restore", "base.txt")
		f.clock.advance(time.Minute)
		f.tick()
		if f.head() != task.MergedCommit || f.task("t1").Status != graph.Done {
			t.Fatal("local dirty checkout did not advance after cleaning")
		}
	})
	f := newOtherGoalFixture(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		name := "a.txt"
		if strings.Contains(req.Items[0].Text, "# Goal\n\nB\n") {
			name = "b.txt"
		}
		requireText(t, req.Items[0].Text, "Integration branch: main")
		return writeSubmit(name, "implemented\n"), nil
	})
	f.until(func() bool {
		return goalTask(t, f, "a", "t1").Status == graph.Done && goalTask(t, f, "b", "t1").Status == graph.Done
	})
	a, b := goalTask(t, f, "a", "t1"), goalTask(t, f, "b", "t1")
	if a.MergedCommit == b.MergedCommit || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != b.MergedCommit {
		t.Fatal(a, b)
	}
	if refs := f.gitCmd("for-each-ref", "--format=%(refname)", "refs/heads/goal/", "refs/remotes/fixture/goal/"); refs != "" {
		t.Fatal(refs)
	}
	f.gitCmd("merge-base", "--is-ancestor", a.MergedCommit, b.MergedCommit)
}

func assertPublishedRange(t *testing.T, f *fixture, head, next string) {
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != next {
		t.Fatal(task)
	}
	merges := runsAt(f.runs("t1"), "merge")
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
	if len(runsAt(f.runs("t1"), "merge")) != count {
		t.Fatal("done task merged twice")
	}
}

func TestE2EMergePushAckLost(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "same_run", true: "restart"}[restart], func(t *testing.T) {
			t.Parallel()
			f := newGitFixture(t, oneTask(), nil)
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
				if f.task("t1").Status != graph.Done {
					t.Error("cleanup preceded done")
				}
				return f.git.RemoveWorktree(ctx, path, branch)
			}
			f.e.deps.Git = g
			if restart {
				f.tick()
				f.waitJobs()
				run := runsAt(f.runs("t1"), "merge")[0]
				if run.Status != "interrupted" || !strings.Contains(run.Result, `"publication_unknown":true`) || f.task("t1").Status != graph.Running {
					t.Fatal(run, f.task("t1"))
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
		})
	}
}

func TestE2EMergeAckLostOnLastTry(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestE2EMergeAckLostOnLastTry") {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()
			mode := variant.name
			f := variant.maker()(t, oneTask(), nil)
			f.e.deps.Limits.MaxAttempts = 1
			pushes := 0
			offline := false
			next := ""
			g := publicationGit{Git: f.git}
			g.push = func(ctx context.Context, remote, commit, branch string) error {
				pushes++
				next = commit
				if mode == "middle" || (pushes == 4 && mode != "absent") {
					if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
						return err
					}
					offline = mode == "offline" || mode == "middle"
				}
				return errors.New("push response failed")
			}
			g.fetch = func(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
				if offline {
					return gitops.CommandResult{}, errors.New("fetch failed")
				}
				return f.git.Fetch(ctx, remote, branch)
			}
			f.e.deps.Git = g
			f.tick()
			f.waitJobs()
			run := runsAt(f.runs("t1"), "merge")[0]
			if mode == "absent" {
				if run.Failure != graph.MergeRaced || pushes != 4 {
					t.Fatal(run, pushes)
				}
				f.tick()
				if f.task("t1").Status != graph.Blocked {
					t.Fatal(f.task("t1"))
				}
				return
			}
			if offline {
				if run.Status != "interrupted" || !strings.Contains(run.Result, `"publication_unknown":true`) {
					t.Fatal(run)
				}
				f.deps.Git = g
				f.e = New(f.deps)
				f.tick()
				f.waitJobs()
				last := runsAt(f.runs("t1"), "merge")
				if len(last) != 2 || last[1].Status != "interrupted" || f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Running {
					t.Fatal(last, f.task("t1"))
				}
				offline = false
				f.e = New(f.deps)
			}
			f.done()
			want := 4
			if mode == "middle" {
				want = 1
			}
			if pushes != want {
				t.Fatal("restart pushed again", pushes)
			}
			assertPublishedRange(t, f, f.base, next)
		})
	}
}

func TestE2EMergeResultWriteFailure(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	var next string
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		next = commit
		execGoal(t, f, `CREATE TRIGGER deny_merge_result BEFORE UPDATE ON runs WHEN OLD.stage='merge' BEGIN SELECT RAISE(FAIL,'result denied'); END`)
		return nil
	}}
	f.tick()
	f.waitJobs()
	if f.task("t1").Status != graph.Running {
		t.Fatal("done without result")
	}
	path, _ := f.e.taskTree(f.task("t1"), 1)
	if _, err := os.Stat(path); err != nil {
		t.Fatal("worktree removed", err)
	}
	execGoal(t, f, "DROP TRIGGER deny_merge_result")
	f.e = New(f.deps)
	f.done()
	assertPublishedRange(t, f, f.base, next)
	if f.provider.count("t1/implementer") != 1 {
		t.Fatal("implementation repeated")
	}
}

func TestE2ECleanupAfterDone(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.tick()
	f.waitJobs()
	run := runsAt(f.runs("t1"), "merge")[0]
	var value mergeResult
	if json.Unmarshal([]byte(run.Result), &value) != nil || run.Status != "succeeded" {
		t.Fatal(run)
	}
	// Simulate an old process cutpoint with cleanup completed but done not yet
	// applied. Restart must judge publication without requiring this tree.
	path, branch := f.e.taskTree(f.task("t1"), 1)
	if err := f.git.RemoveWorktree(f.ctx, path, branch); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	f.done()
	assertPublishedRange(t, f, value.ExpectedOld, value.New)
}

func publishHeadSyncedAttempt(t *testing.T, f *fixture) (string, string) {
	first := seedSyncReviewFix(t, f)
	head := moveSyncHead(f, "upstream.txt", "new main\n")
	a := restartSync(t, f)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "Keep synced tree", "tests_run": []string{"fixture"}, "dispositions": []map[string]any{{"finding": 1, "action": "rejected", "reason": "already correct"}}})), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(1), nil })
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || f.task("t1").Status != graph.Running {
		t.Fatal(out, f.task("t1"))
	}
	implements := runsAt(f.runs("t1"), "implement")
	note := readHeadSync(syncEvents(t, f, implements[len(implements)-1].ID))
	if note == nil || note.Outcome != "merged" || note.From != first.base || note.To != head || note.Candidate == "" {
		t.Fatal("missing actual merged head sync", note)
	}
	return head, out.event.Commit
}

func TestE2ECleanupAfterDoneWithHeadSync(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	head, next := publishHeadSyncedAttempt(t, f)
	implements := f.provider.count("t1/implementer")
	reviews := f.provider.count("t1/reviewer")
	captures, gates := len(runsAt(f.runs("t1"), "capture")), len(runsAt(f.runs("t1"), "gate"))
	// Stop after durable publication, before done, with the task tree gone.
	path, branch := f.e.taskTree(f.task("t1"), 1)
	if err := f.git.RemoveWorktree(f.ctx, path, branch); err != nil {
		t.Fatal(err)
	}
	pushes := 0
	f.deps.Git = publicationGit{Git: f.git, push: func(context.Context, string, string, string) error {
		pushes++
		return errors.New("unexpected second publication")
	}}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("published attempt was reset", task)
	}
	f.done()
	assertPublishedRange(t, f, head, next)
	if pushes != 0 || f.provider.count("t1/implementer") != implements || f.provider.count("t1/reviewer") != reviews || len(runsAt(f.runs("t1"), "capture")) != captures || len(runsAt(f.runs("t1"), "gate")) != gates {
		t.Fatal("published task executed again")
	}
}

// An unchanged first-round capture needs an actual recorded fix origin.
func recordUnchangedOrigin(t *testing.T, f *fixture) {
	f.transition("goal-review", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	id, _, err := f.db.StartGoalReviewRun(f.ctx, "g1", "goal-review", "", f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{"needs":"fix","added_task":"goal-review","verdict":"changes_requested","findings":[]}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestE2EUnchangedCandidateAlreadyInMain(t *testing.T) {
	t.Parallel()
	tasks := oneTask()
	tasks[0].ID = "goal-review"
	f := newGitFixture(t, tasks, nil)
	recordUnchangedOrigin(t, f)
	f.provider.set("goal-review/implementer", func(context.Context, codex.Request, int) (codex.Response, error) { return unchangedSubmit(), nil })
	f.transition("goal-review", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("goal-review"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if a.candidate != a.base {
		t.Fatal("unchanged capture changed the candidate", a.candidate, a.base)
	}
	a.entry = "merge"
	head := commitOnMain(f, "unrelated.txt", "external main change\n")
	f.moveMain(head)
	pushes := 0
	f.e.deps.Git = publicationGit{Git: f.git, push: func(context.Context, string, string, string) error { pushes++; return errors.New("unexpected push") }}
	out := f.e.runAttempt(f.ctx, a, false)
	if out.err != nil || out.event.Commit != head || pushes != 0 || len(runsAt(f.runs("goal-review"), "gate")) != 0 {
		t.Fatal(out, pushes)
	}
	if err := f.e.transition(f.ctx, f.task("goal-review"), out.event); err != nil {
		t.Fatal(err)
	}
	if task := f.task("goal-review"); task.Status != graph.Done || task.MergedCommit != head {
		t.Fatal(task)
	}
	run := runsAt(f.runs("goal-review"), "merge")[0]
	var value mergeResult
	if json.Unmarshal([]byte(run.Result), &value) != nil || value.ExpectedOld != head || value.New != head {
		t.Fatal(run)
	}
}

func TestE2ELocalMainAdvancedAfterPush(t *testing.T) {
	t.Parallel()
	for _, tracked := range []bool{false, true} {
		t.Run(map[bool]string{false: "untracked", true: "tracked"}[tracked], func(t *testing.T) {
			t.Parallel()
			f := newDirtyMerge(t, tracked, false)
			task := f.task("t1")
			if f.gitCmd("rev-parse", "main") != f.base || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != task.MergedCommit || !strings.Contains(f.log.String(), "local main not advanced") {
				t.Fatal(task, f.log.String())
			}
			if f.gitCmd("stash", "list") != "" {
				t.Fatal("stashed user edits")
			}
			if tracked {
				f.gitCmd("restore", "base.txt")
			} else {
				if err := os.Remove(filepath.Join(f.dir, "t1.txt")); err != nil {
					t.Fatal(err)
				}
			}
			f.clock.advance(time.Minute)
			f.tick()
			if f.gitCmd("rev-parse", "main") != task.MergedCommit || f.task("t1").Status != graph.Done {
				t.Fatal("local advance not retried")
			}
		})
	}
}
