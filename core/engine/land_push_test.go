package engine

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/release"
)

type stoppedPushGit struct {
	Git
	cancel context.CancelFunc
}

func (g stoppedPushGit) PushCommit(ctx context.Context, remote, head, branch string) error {
	err := g.Git.PushCommit(ctx, remote, head, branch)
	if err == nil && branch == "main" {
		g.cancel() // Server accepted the head; the DB has not recorded landed yet.
	}
	return err
}

type mergedHosting struct{ *testHosting }

func (h mergedHosting) OpenPR(context.Context, string, string) (int, string, bool, bool, []gitops.CommandResult, error) {
	records, err := h.record("list-merged", "")
	return 0, "", false, false, records, err
}

func checkPushBoundary(t *testing.T, f *fixture, head string) {
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != "" || f.gitCmd("rev-parse", "goal/g1") != head || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != head {
		t.Fatal("did not interrupt between push and landed record", goal, err)
	}
}

func TestLandDoesNotCompleteUnvalidatedRemoteHead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	if err := f.git.PushCommit(f.ctx, "fixture", head, "main"); err != nil {
		t.Fatal(err)
	}
	h := enableRelease(f)
	f.e.deps.Hosting = mergedHosting{h}
	rn := f.e.releaser()
	if err := rn.Release(f.ctx, release.Target{Task: f.task("t1"), Head: head}, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != "" || releaseRuns(f)[0].Status != "failed" {
		t.Fatal("unvalidated remote head was marked landed", goal, err)
	}
}

func checkAcceptedPushComment(t *testing.T, h *testHosting) {
	calls, comment := h.snapshot()
	if !strings.Contains(calls, "comment") {
		t.Fatal("landing result was not posted", calls)
	}
	for _, want := range []string{"## Verdict: PASS", `- ["go" "version"]: exit 0`, `- ["go" "env" "GOVERSION"]: exit 0`} {
		if !strings.Contains(comment, want) {
			t.Fatalf("landing comment missing %q:\n%s", want, comment)
		}
	}
	if strings.Contains(comment, "CHANGES_REQUESTED") || strings.Contains(comment, "gate 실패") {
		t.Fatal("validated landing comment reports a failure", comment)
	}
}

func TestLandRestartAfterAcceptedPushAndMergedPR(t *testing.T) {
	t.Parallel()
	for _, openRun := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancelled", true: "open run"}[openRun], func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			f.setGate([]string{"go", "version"}, []string{"go", "env", "GOVERSION"})
			prepareRelease(f)
			head := f.gitCmd("rev-parse", "goal/g1")
			h := enableRelease(f)
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			f.e.deps.Git = stoppedPushGit{Git: f.git, cancel: cancel}
			var writes *sql.DB
			rn := f.e.releaser()
			err := rn.Release(ctx, release.Target{Task: f.task("t1"), Head: head}, func(id int64) {
				if openRun {
					writes = stopLandWrite(t, f, id, "result")
				}
			})
			if openRun {
				if err == nil {
					t.Fatal("open run write failure was hidden")
				}
				if _, err := writes.ExecContext(f.ctx, "DROP TRIGGER stop_land_write"); err != nil {
					t.Fatal(err)
				}
				if run := releaseRuns(f)[0]; run.Status != "running" || run.Result != "" {
					t.Fatal("did not leave a process-stop boundary", run)
				}
			}
			checkPushBoundary(t, f, head)
			gates := len(runsAt(f.runs("t1"), "gate"))
			f.deps.Hosting = mergedHosting{h}
			reopenLand(t, f)
			run := waitRelease(f, 2)
			goal, err := f.db.Goal(f.ctx, "g1")
			if err != nil || goal.LandedCommit != head || run.Status != "succeeded" || releaseValue(t, run).MergedCommit != head {
				t.Fatal("accepted landing was not completed", goal, run, err)
			}
			if _, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
				t.Fatal("Goal branch not deleted", err)
			}
			if len(runsAt(f.runs("t1"), "gate")) != gates || f.provider.count("/reviewer") != 1 {
				t.Fatal("validated landing was unnecessarily gated or reviewed again")
			}
			checkAcceptedPushComment(t, h)
		})
	}
}

func (g stoppedPushGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
