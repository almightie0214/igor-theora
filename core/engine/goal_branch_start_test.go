package engine

import (
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EGoalBranchRejectsUnknownRemoteBase(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"no upstream", "missing tracking ref", "fetch failure", "missing remote head"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			remote, remoteHead := remoteMainAhead(f)
			if remoteHead == f.base {
				t.Fatal("fixture must have a stale local main")
			}
			breakGoalUpstream(f, fault)
			f.e.deps.Limits.MaxAttempts = 1
			f.until(func() bool {
				task := f.task("t1")
				return task.Status == graph.Blocked || task.Status == graph.Done
			})
			if task := f.task("t1"); task.Status != graph.Blocked || task.BlockedReason != string(graph.InternalError) || task.MergedCommit != "" {
				t.Fatalf("unknown remote base did not fail prepare: %+v", task)
			}
			runs := f.runs("t1")
			prepares := runsAt(runs, "prepare")
			if len(prepares) != 1 || prepares[0].Failure != graph.InternalError || len(runsAt(runs, "implement")) != 0 {
				t.Fatalf("unexpected stages after failed prepare: %+v", runs)
			}
			if head, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
				t.Fatalf("failed prepare published a Goal ref: %s %v %v", head, exists, err)
			}
			if f.gitCmd("rev-parse", "main") != f.base {
				t.Fatal("failed prepare changed local main")
			}
			// Repair the remote inputs. A later creation must use the remote head,
			// not retain a stale Goal ref from the failed prepare.
			f.gitCmd("remote", "set-url", "origin", remote)
			f.gitCmd("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
			f.gitCmd("fetch", "origin", "main")
			f.gitCmd("branch", "--set-upstream-to=origin/main", "main")
			head, err := f.e.goalHead(f.ctx, "g1")
			if err != nil || head != remoteHead {
				t.Fatalf("creation after repair: %s %v, want %s", head, err, remoteHead)
			}
		})
	}
}

func breakGoalUpstream(f *fixture, fault string) {
	switch fault {
	case "no upstream":
		f.gitCmd("branch", "--unset-upstream", "main")
	case "missing tracking ref":
		f.gitCmd("update-ref", "-d", "refs/remotes/origin/main")
	case "fetch failure":
		f.gitCmd("remote", "set-url", "origin", filepath.Join(f.t.TempDir(), "absent"))
	case "missing remote head":
		// Git can resolve and fetch this upstream, but the expected remote
		// main ref is unavailable. Reading that ref must fail closed too.
		f.gitCmd("config", "remote.origin.fetch", "+refs/heads/main:refs/remotes/origin/base")
		f.gitCmd("update-ref", "refs/remotes/origin/base", f.gitCmd("rev-parse", "refs/remotes/origin/main"))
		f.gitCmd("update-ref", "-d", "refs/remotes/origin/main")
		if remote, ok, err := f.git.Upstream(f.ctx, "main"); err != nil || !ok || remote != "origin" {
			f.t.Fatalf("upstream setup: %s %v %v", remote, ok, err)
		}
		if _, err := f.git.Fetch(f.ctx, "origin", "main"); err != nil {
			f.t.Fatalf("fetch setup: %v", err)
		}
	}
}

func TestGoalFixtureGateKeepsRemoteBoundaries(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"aligned", "origin", "remote ahead", "local ahead"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			before := f.base
			origin, originHead := "", ""
			switch state {
			case "origin":
				origin, originHead = remoteMainAhead(f)
			case "remote ahead", "local ahead":
				f.write("ahead.txt", "independent commit\n")
				f.gitCmd("add", "ahead.txt")
				f.gitCmd("commit", "-qm", "Independent fixture commit")
				if state == "remote ahead" {
					f.gitCmd("push", "fixture", "main")
					before = f.gitCmd("rev-parse", "HEAD")
					f.gitCmd("reset", "--hard", f.base)
				}
			}
			f.setGate(childArgs("fail"))
			want := before
			if state == "aligned" {
				want = f.base
			}
			if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "refs/heads/main"); got != want {
				t.Fatalf("fixture remote changed incorrectly: %s, want %s", got, want)
			}
			if origin != "" && f.gitCmd("--git-dir="+origin, "rev-parse", "refs/heads/main") != originHead {
				t.Fatal("gate setup rewrote the test's origin")
			}
		})
	}
}
