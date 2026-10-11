package engine

import (
	"context"
	"database/sql"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	_ "modernc.org/sqlite"
)

func (f *fixture) gitOK(args ...string) bool {
	cmd := exec.Command("git", fixtureGitArgs(f.dir, args...)...)
	return cmd.Run() == nil
}

func TestE2ETasksMergeIntoGoalBranch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	other := graph.Goal{ID: "g2", Title: "Other", Spec: "Second goal", Issue: 9}
	tasks := []graph.Task{{GoalID: "g2", ID: "t2", Title: "t2", Spec: "Implement t2", Status: graph.Pending, Touches: []string{"t2.txt"}}}
	if err := f.db.AddGoal(f.ctx, other, tasks, nil); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool {
		a, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
		b, err2 := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"})
		return err == nil && err2 == nil && a.Status == graph.Done && b.Status == graph.Done
	})
	if f.gitCmd("rev-parse", "main") != f.base {
		t.Fatal("project branch moved")
	}
	a := goalTask(t, f, "g1", "t1")
	b := goalTask(t, f, "g2", "t2")
	if f.gitCmd("rev-parse", "refs/heads/goal/g1") != a.MergedCommit || f.gitCmd("rev-parse", "refs/heads/goal/g2") != b.MergedCommit {
		t.Fatalf("goal heads g1=%s g2=%s", a.MergedCommit, b.MergedCommit)
	}
	if a.MergedCommit == b.MergedCommit || f.gitOK("merge-base", "--is-ancestor", a.MergedCommit, "refs/heads/goal/g2") {
		t.Fatal("goals were not merged separately")
	}
}

func TestE2EGoalBranchAfterUnlandedGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	first := f.task("t1").MergedCommit
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Later", Spec: "Separate Goal", Issue: 9}, []graph.Task{{GoalID: "g2", ID: "t2", Title: "t2", Spec: "Implement t2", Status: graph.Pending, Touches: []string{"t2.txt"}}}, nil); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return goalTask(t, f, "g2", "t2").Status == graph.Done })
	second := goalTask(t, f, "g2", "t2").MergedCommit
	base := runsAt(goalAttemptRuns(t, f, "g2", "t2"), "implement")[0].BaseCommit
	head, err := f.e.deps.Git.Head(f.ctx)
	if err != nil || head != f.base || base != f.base || f.gitOK("merge-base", "--is-ancestor", first, second) {
		t.Fatalf("later Goal inherited unlanded commit: head=%s base=%s error=%v", head, base, err)
	}
}

func TestE2EGoalBranchDoesNotRebuild(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("core/change.go", "package change\n"), nil
	})
	enableBuild(f)
	f.e.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		t.Error("Goal merge invoked a rebuild command")
		return gate.CommandResult{}, nil
	}
	f.done()
	f.tick()
	if !f.e.buildOn || f.e.buildHead != f.base || f.e.building != nil || f.e.switching != nil {
		t.Fatal("Goal merge changed rebuild state")
	}
	if merged := f.task("t1").MergedCommit; merged == "" || merged == f.base || f.gitCmd("rev-parse", "main") != f.base {
		t.Fatal("fixture did not merge code exclusively into the Goal")
	}
}

func TestE2EGoalBranchFromRemoteMain(t *testing.T) {
	t.Parallel()
	t.Run("remote tracking", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		_, remoteHead := remoteMainAhead(f)
		f.done()
		base := runsAt(f.runs("t1"), "implement")[0].BaseCommit
		if base != remoteHead || !f.gitOK("merge-base", "--is-ancestor", remoteHead, "refs/heads/goal/g1") {
			t.Fatalf("base %s remote %s", base, remoteHead)
		}
		if f.gitCmd("rev-parse", "main") != f.base {
			t.Fatal("local project branch was used")
		}
	})
	t.Run("landed not ancestor", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		side := danglingCommit(f)
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "old", Title: "Old", Spec: "Predecessor", Issue: 9}, []graph.Task{{GoalID: "old", ID: "t1", Title: "t1", Spec: "Done first", Status: graph.Pending}}, nil); err != nil {
			t.Fatal(err)
		}
		execGoal(t, f, "INSERT INTO task_edges (goal_id,from_goal,from_task,to_task) VALUES ('g1','old','t1','t1')")
		execGoal(t, f, "UPDATE goals SET landed_commit=? WHERE id='old'", side)
		remoteMainAhead(f)
		f.until(func() bool {
			task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
			return err == nil && task.Status == graph.Blocked
		})
		task := goalTask(t, f, "g1", "t1")
		if task.BlockedReason != string(graph.InternalError) {
			t.Fatalf("prepare failure: %+v", task)
		}
		prepares := runsAt(goalAttemptRuns(t, f, "g1", "t1"), "prepare")
		if len(prepares) == 0 || prepares[0].Failure != graph.InternalError {
			t.Fatalf("prepare runs: %+v", prepares)
		}
	})
}

func TestE2EGoalBranchStartsWithDesign(t *testing.T) {
	t.Parallel()
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		f.done()
		if strings.Contains(f.gitCmd("log", "--format=%s", "refs/heads/goal/g1"), "Design ") {
			t.Fatal("empty design created a commit")
		}
	})
	t.Run("file", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		const body = "design body\n"
		execGoal(t, f, "UPDATE goals SET design=? WHERE id='g1'", body)
		f.done()
		commits := strings.Fields(f.gitCmd("rev-list", "--reverse", f.base+"..refs/heads/goal/g1"))
		if len(commits) == 0 || f.gitCmd("log", "-1", "--format=%s", commits[0]) != "Design g1" {
			t.Fatalf("first commit: %v", commits)
		}
		if got := f.gitCmd("show", commits[0]+":docs/design/g1.md"); got != strings.TrimSpace(body) {
			t.Fatalf("design file %q", got)
		}
	})
	t.Run("remote", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		execGoal(t, f, "UPDATE goals SET design=? WHERE id='g1'", "remote design\n")
		_, remoteHead := remoteMainAhead(f)
		f.done()
		commits := strings.Fields(f.gitCmd("rev-list", "--reverse", remoteHead+"..refs/heads/goal/g1"))
		if len(commits) == 0 || f.gitCmd("log", "-1", "--format=%s", commits[0]) != "Design g1" {
			t.Fatalf("first commit: %v", commits)
		}
		if parent := f.gitCmd("rev-parse", commits[0]+"^"); parent != remoteHead {
			t.Fatalf("design parent %s remote %s", parent, remoteHead)
		}
	})
}

func TestE2EGoalBranchHeadSync(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	started, release := make(chan struct{}), make(chan struct{})
	f.provider.set("t2/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return writeSubmit("t2.txt", "t2\n"), nil
	})
	f.until(func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	merged := f.task("t1").MergedCommit
	close(release)
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	run := runsAt(f.runs("t2"), "capture")[0]
	note := readCaptureSync(syncEvents(t, f, run.ID))
	if note == nil || note.To != merged || f.gitCmd("rev-parse", "main") != f.base {
		t.Fatalf("capture sync %+v main moved=%v", note, f.gitCmd("rev-parse", "main") != f.base)
	}
}

func TestE2EGoalBranchIgnoresMain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.gitCmd("branch", "goal/g2", f.base)
	mainHead := ""
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("main-only.txt", "operator change\n")
		f.gitCmd("add", "main-only.txt")
		f.gitCmd("commit", "-qm", "Advance only main")
		mainHead = f.gitCmd("rev-parse", "main")
		for _, ref := range []string{"goal/g1", "goal/g2"} {
			if f.gitCmd("rev-parse", ref) != f.base {
				t.Fatalf("main commit moved %s", ref)
			}
		}
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.done()
	if f.gitCmd("rev-parse", "main") != mainHead || f.gitCmd("rev-parse", "goal/g2") != f.base {
		t.Fatal("merge changed main or the unrelated Goal")
	}
	merged := f.task("t1").MergedCommit
	if f.gitOK("merge-base", "--is-ancestor", mainHead, merged) {
		t.Fatal("Task incorporated main instead of its Goal head")
	}
	capture := runsAt(f.runs("t1"), "capture")[0]
	if readCaptureSync(syncEvents(t, f, capture.ID)) != nil {
		t.Fatal("main advancement triggered capture sync")
	}
}

func TestE2EGoalBranchRestartIgnoresMain(t *testing.T) {
	t.Parallel()
	f, _ := syncFixture(t)
	first := seedSyncReviewFix(t, f)
	base, candidate := first.base, first.candidate
	f.write("main-only.txt", "operator change\n")
	f.gitCmd("add", "main-only.txt")
	f.gitCmd("commit", "-qm", "Advance main before restart")
	a := restartSync(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	note := readHeadSync(syncEvents(t, f, a.runID))
	if note == nil || note.Outcome != "same" || note.To != base || a.base != base || a.candidate != candidate {
		t.Fatalf("restart followed main: note=%+v base=%s candidate=%s", note, a.base, a.candidate)
	}
	if f.gitCmd("rev-parse", "goal/g1") != base {
		t.Fatal("restart moved Goal ref")
	}
}

func TestE2EGoalBranchPushed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	remote := f.t.TempDir()
	f.gitCmd("init", "--bare", remote)
	f.gitCmd("remote", "add", "origin", remote)
	f.gitCmd("push", "-u", "origin", "main")
	f.done()
	task := f.task("t1")
	if got := f.gitCmd("--git-dir="+remote, "rev-parse", "refs/heads/goal/g1"); got != task.MergedCommit {
		t.Fatalf("remote %s merged %s", got, task.MergedCommit)
	}
	if settings := f.gitCmd("config", "--local", "--list"); strings.Contains(settings, "branch.goal/g1.") {
		t.Fatalf("Goal publication created upstream configuration: %s", settings)
	}
	if up := f.gitCmd("rev-parse", "--abbrev-ref", "main@{upstream}"); up != "origin/main" {
		t.Fatalf("publication changed main upstream: %s", up)
	}
}

func goalTask(t *testing.T, f *fixture, goal, id string) graph.Task {
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func goalAttemptRuns(t *testing.T, f *fixture, goal, id string) []store.Run {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: goal, ID: id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func remoteMainAhead(f *fixture) (string, string) {
	remote := f.t.TempDir()
	f.gitCmd("init", "--bare", remote)
	f.gitCmd("remote", "add", "origin", remote)
	f.gitCmd("push", "-u", "origin", "main")
	f.write("remote.txt", "remote\n")
	f.gitCmd("add", "remote.txt")
	f.gitCmd("commit", "-qm", "Remote only")
	head := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("push", "origin", "main")
	f.gitCmd("reset", "--hard", f.base)
	return remote, head
}

func danglingCommit(f *fixture) string {
	f.write("side.txt", "side\n")
	f.gitCmd("add", "side.txt")
	f.gitCmd("commit", "-qm", "Side")
	side := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("reset", "--hard", f.base)
	return side
}

func execGoal(t *testing.T, f *fixture, query string, args ...any) {
	abs, err := filepath.Abs(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), OmitHost: true}
	q := url.Values{"_pragma": {"busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
