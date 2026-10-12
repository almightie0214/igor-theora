package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EDesignCommittedOnRegistration(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"", "Design A\n", "Design A\r\n"} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			tasks := append(oneTask(), graph.Task{ID: "pending", Title: "Pending", Spec: "Wait", Touches: []string{"pending.txt"}, Status: graph.Pending})
			f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "pending"}})
			f.provider.set("pending/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("ask_user", map[string]any{"question": "Keep Goal open for design updates"})), nil
			})
			updateDesign(t, f, body)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				goal, err := f.db.Goal(f.ctx, "g1")
				if err != nil || goal.DesignPublished != store.DesignHash(body) {
					t.Error(goal, err)
				}
				head := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main")
				if body != "" {
					if f.gitCmd("log", "-1", "--format=%s", head) != "Design g1" {
						t.Error("design not first")
					}
					requireText(t, req.Items[0].Text, "Design: docs/design/g1.md")
					data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "docs", "design", "g1.md"))
					if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != strings.ReplaceAll(body, "\r\n", "\n") {
						t.Error(string(data), err)
					}
					// This update is accepted before the final Task completes.
					updateDesign(t, f, "Design B\n")
				} else if strings.Contains(f.gitCmd("log", "--format=%s", head), "Design g1") {
					t.Error("empty design committed")
				}
				return writeSubmit("t1.txt", "implemented\n"), nil
			})
			// Let the final Task finish without another scheduler tick. Its accepted
			// update is still pending when the next tick first collects done.
			f.tick()
			f.waitJobs()
			f.tick()
			if f.task("t1").Status != graph.Done {
				t.Fatal("final Task did not finish", f.task("t1"))
			}
			if body == "" {
				return
			}
			f.tick()
			if f.gitCmd("show", "fixture/main:docs/design/g1.md") != "Design B" {
				t.Fatal("late update missing")
			}
			updateDesign(t, f, body)
			f.tick()
			if f.gitCmd("show", "fixture/main:docs/design/g1.md") != "Design A" {
				t.Fatal("A to B to A was not written")
			}
			hash, err := f.git.LatestDesignHash(f.ctx, "g1", f.gitCmd("rev-parse", "fixture/main"))
			if err != nil || hash != store.DesignHash(body) {
				t.Fatal(hash, err)
			}
			head := f.gitCmd("rev-parse", "fixture/main")
			f.tick()
			if f.gitCmd("rev-parse", "fixture/main") != head {
				t.Fatal("unchanged design repeated")
			}
			updateDesign(t, f, "")
			f.tick()
			goal, err := f.db.Goal(f.ctx, "g1")
			if err != nil || goal.DesignPublished != "" || f.gitCmd("rev-parse", "fixture/main") != head {
				t.Fatal(goal, err)
			}
		})
	}
}

func TestDesignTaskEditsRemainOnMain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Card design\n")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("docs/design/g1.md", "Task edited design\n"), nil
	})
	f.done()
	head := f.task("t1").MergedCommit
	f.tick()
	if f.gitCmd("rev-parse", "fixture/main") != head || f.gitCmd("show", "fixture/main:docs/design/g1.md") != "Task edited design" {
		t.Fatal("Task edit reset")
	}
}

func TestDesignAckLostAfterFileEdit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Card design\n")
	pushes := 0
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		pushes++
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		return errors.New("response lost")
	}}
	f.tick()
	if f.task("t1").Status == graph.Running {
		t.Fatal("unacknowledged design admitted")
	}
	// A separately reviewed Task changed the published file before the engine
	// could save the hash. The design subject, not the file, is authoritative.
	f.gitCmd("merge", "--ff-only", "fixture/main")
	f.write("docs/design/g1.md", "Task edited design\n")
	f.gitCmd("add", "docs/design/g1.md")
	f.gitCmd("commit", "-qm", "Task edited design")
	f.moveMain("HEAD")
	head := f.gitCmd("rev-parse", "fixture/main")
	f.e.deps.Git = f.git
	if _, err := f.e.syncGoalDesigns(f.ctx); err != nil {
		t.Fatal(err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.DesignPublished != store.DesignHash(goal.Design) || f.gitCmd("rev-parse", "fixture/main") != head || pushes != 1 {
		t.Fatal(goal, err, pushes)
	}
	f.done()
	if f.gitCmd("show", "fixture/main:docs/design/g1.md") != "Task edited design" {
		t.Fatal("ack reconciliation rewrote file")
	}
}

func TestE2EDesignPublishFailureIsPerGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Unpublished design\n")
	goal := graph.Goal{ID: "g2", Title: "Other", Spec: "Other", Issue: 9}
	task := graph.Task{GoalID: "g2", ID: "t2", Title: "Other", Spec: "Other", Status: graph.Pending, Touches: []string{"t2.txt"}}
	if err := f.db.AddGoal(f.ctx, goal, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if f.gitCmd("log", "-1", "--format=%s", commit) == "Design g1" {
			return errors.New("design denied")
		}
		return f.git.PushCommit(ctx, remote, commit, branch)
	}}
	f.until(func() bool { return goalTask(t, f, "g2", "t2").Status == graph.Done })
	if f.provider.count("t1/implementer") != 0 || f.task("t1").Status == graph.Running || !strings.Contains(f.log.String(), "design publication failed") {
		t.Fatal(f.task("t1"), f.log.String())
	}
	updateDesign(t, f, "")
	f.done()
	if f.gitOK("cat-file", "-e", "fixture/main:docs/design/g1.md") {
		t.Fatal("empty card wrote a file")
	}
}

func TestMaestroReadsRemoteMain(t *testing.T) {
	t.Parallel()
	for _, once := range []bool{false, true} {
		t.Run(map[bool]string{false: "automatic", true: "once"}[once], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			updateDesign(t, f, "Remote design\n")
			f.write("docs/design/g1.md", "Local untracked design\n")
			if _, err := f.e.syncGoalDesigns(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.gitCmd("rev-parse", "main") != f.base {
				t.Fatal("local advance was not blocked")
			}
			blockForMaestro(f, "t1")
			f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
				data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "maestro", "docs", "design", "g1.md"))
				if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != "Remote design\n" {
					t.Error(string(data), err)
				}
				return response(toolCall("escalate", map[string]any{"reason": "Ask operator"})), nil
			})
			if once {
				err := MaestroOnce(f.ctx, f.deps, Trigger{Task: graph.TaskRef{GoalID: "g1", ID: "t1"}})
				var decision *ErrMaestroResult
				if !errors.As(err, &decision) {
					t.Fatal(err)
				}
			} else {
				f.until(func() bool { return f.provider.count("t1/maestro") == 1 })
				f.waitJobs()
			}
			runs := runsAt(f.runs("t1"), "maestro")
			if len(runs) != 1 || runs[0].BaseCommit != f.gitCmd("rev-parse", "fixture/main") {
				t.Fatal(runs)
			}
		})
	}
}
