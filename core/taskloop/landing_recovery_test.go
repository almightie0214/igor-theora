package taskloop_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestResumeInterruptedLocalLanding(t *testing.T) {
	t.Parallel()
	if id := os.Getenv("THEORA_TEST_LANDING_TASK"); id != "" {
		runLandingChild(t, id)
		return
	}
	root := testdir.New(t)
	g, o, _ := fixture(t, root)
	origin := fakeOrigin(t, g)
	old := git(t, g.Repo, "rev-parse", "HEAD")
	put(t, filepath.Join(g.Repo, "base"), "staged")
	git(t, g.Repo, "add", "base")
	put(t, filepath.Join(g.Repo, "base"), "unstaged")
	interruptLocalLanding(t, g, o, root)
	var commit, status string
	err := taskDB(t).QueryRow(`select commit_hash,status from landings join tasks on task_id=id where id=?`, g.ID).Scan(&commit, &status)
	if err != nil || commit != git(t, origin, "rev-parse", g.Base) || status != "landing" {
		t.Fatalf("interrupted landing record: %s, %s: %v", commit, status, err)
	}
	if git(t, g.Repo, "rev-parse", "HEAD") != old || get(t, g.Repo, "result") != "candidate" || git(t, g.Repo, "show", ":result") != "candidate" {
		t.Fatal("expected installed files and index before base update")
	}
	resumeAfterLocalInterruption(t, g, o, commit)
}

func resumeAfterLocalInterruption(t *testing.T, g taskloop.Task, o options, commit string) {
	t.Helper()
	// An unrelated edit during downtime must survive rollback and replay.
	put(t, filepath.Join(g.Repo, "later"), "after crash")
	empty := &script{}
	o.Orchestrator, o.Implementer, o.Reviewer = empty, empty, empty
	res := runPassed(t, g, o)
	checkLandingRecord(t, g, res)
	if res.Commit != commit || len(empty.requests) != 0 || res.Round != 1 || git(t, g.Repo, "rev-parse", g.Base) != commit {
		t.Fatalf("resume reran completed work: %+v, model calls %d", res, len(empty.requests))
	}
	if get(t, g.Repo, "base") != "unstaged" || git(t, g.Repo, "show", ":base") != "staged" || get(t, g.Repo, "later") != "after crash" || get(t, g.Repo, "result") != "candidate" {
		t.Fatal("human work or staging lost during recovery")
	}
	internal := filepath.Join(filepath.Dir(filepath.Dir(res.Dir)), "internal.git")
	if git(t, internal, "ls-tree", res.Backup, "--", "result") != "" || git(t, internal, "show", res.Backup+":later") != "after crash" {
		t.Fatal("new backup must contain the human edit and omit harness-installed files")
	}
}

func runLandingChild(t *testing.T, id string) {
	t.Helper()
	home := os.Getenv("THEORA_HOME")
	profile, err := config.Profile()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &script{}
	writeAndPass(p, "result", "candidate")
	o := options{t: t, Implementer: p, Reviewer: p, Orchestrator: &script{turns: []codex.Response{pieceCycle()}}}
	o.Options = taskloop.Options{Home: home, Profile: profile, Store: db,
		StartWorker: func(_ context.Context, _ string, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return worker{dir: dir, cache: env.Cache}, nil
		}}
	res, err := run(t.Context(), id, o)
	t.Fatalf("harness returned before interruption: %+v: %v", res, err)
}

func interruptLocalLanding(t *testing.T, g taskloop.Task, o options, root string) {
	t.Helper()
	hooks := filepath.Join(root, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	putExecutable(t, filepath.Join(hooks, "reference-transaction"), strings.ReplaceAll(`#!/bin/sh
test "$1" = prepared || exit 0
grep -q ' refs/heads/main$' || exit 0
test -f 'HOOKS/release' && exit 0
touch 'HOOKS/ready'
while ! test -f 'HOOKS/release'; do sleep 0.05; done
exit 1
`, "HOOKS", filepath.ToSlash(hooks)))
	git(t, g.Repo, "config", "core.hooksPath", hooks)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestResumeInterruptedLocalLanding$")
	cmd.Env = append(os.Environ(), "THEORA_TEST_LANDING_TASK="+g.ID, "THEORA_HOME="+o.Home, "USERPROFILE="+o.Profile, "HOME="+o.Profile)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(hooks, "release")
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			os.WriteFile(release, nil, 0600)
			cmd.Wait()
		}
	}()
	waitForFixturePath(t, filepath.Join(hooks, "ready"), true)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	put(t, release, "abort pending ref update")
	if err := cmd.Wait(); err == nil {
		t.Fatal("child was not killed")
	}
	waitForFixturePath(t, filepath.Join(g.Repo, ".git", "refs", "heads", "main.lock"), false)
}

func waitForFixturePath(t *testing.T, name string, want bool) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		_, err := os.Stat(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if (err == nil) == want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s (present=%v)", name, want)
}

func TestLandingRechecksOnRejectedPush(t *testing.T) {
	t.Parallel()
	for _, moment := range []string{"before-advertisement", "after-advertisement"} {
		t.Run(moment, func(t *testing.T) {
			t.Parallel()
			checkRejectedPush(t, moment)
		})
	}
}

func checkRejectedPush(t *testing.T, moment string) {
	t.Helper()
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	origin := fakeOrigin(t, g)
	peer := filepath.Join(root, "peer")
	git(t, root, "clone", "--local", origin, peer)
	put(t, filepath.Join(peer, "concurrent"), "other commit")
	git(t, peer, "add", "concurrent")
	git(t, peer, "commit", "-m", "advance just before push")
	newBase := git(t, peer, "rev-parse", "HEAD")
	git(t, peer, "push", "origin", "HEAD:refs/heads/queued")
	if moment == "before-advertisement" {
		// The client learns about the concurrent commit from receive-pack.
		receive := filepath.Join(root, "receive.sh")
		putExecutable(t, receive, `#!/bin/sh
git --git-dir="$1" update-ref refs/heads/main refs/heads/queued &&
exec git-receive-pack "$@"
`)
		git(t, g.Repo, "config", "remote.origin.receivepack", "'"+strings.ReplaceAll(filepath.ToSlash(receive), "'", `'\''`)+"'")
	} else {
		// The server sees the concurrent commit only while applying the advertised update.
		hooks := filepath.Join(root, "hooks")
		if err := os.Mkdir(hooks, 0700); err != nil {
			t.Fatal(err)
		}
		putExecutable(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\ngit --git-dir=\"$2\" update-ref refs/heads/main refs/heads/queued\n")
		git(t, g.Repo, "config", "core.hooksPath", hooks)
	}
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready"))}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "first pass")), reply(report("done", "merged pass"))}}
	res := runPassed(t, g, o)
	v := gateResults(t)
	if res.Round != 2 || len(v) != 2 || !v[0].Pass || !v[1].Pass || git(t, g.Repo, "rev-parse", res.Commit+"^") != newBase {
		t.Fatalf("push rejection must trigger another gate: %+v, %d verdicts", res, len(v))
	}
	if git(t, origin, "rev-parse", g.Base) != res.Commit || get(t, g.Repo, "concurrent") != "other commit" || get(t, g.Repo, "result") != "candidate" {
		t.Fatal("remote and local history differ after the retry")
	}
}
