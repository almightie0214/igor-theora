package taskloop_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 24: local settings influence the published file and stay out of its commit.
// The commit carries the identity the project's own Git configuration gives.
func TestLocalSettingsStayLocal(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.git("config", "user.name", "Project Author")
	f.git("config", "user.email", "author@project.test")
	testdir.Write(t, filepath.Join(f.task.Repo, "language.local"), "welsh\n")
	copySetting := "cat language.local > language.txt"
	f.impl = turns(respond(call("shell", "command", copySetting), done()))
	f.finish()
	if got := f.git("show", "main:language.txt"); got != "welsh" {
		t.Fatal(got)
	}
	if files := f.git("ls-tree", "--name-only", "main", "language.local"); files != "" {
		t.Fatalf("local config published: %s", files)
	}
	const ident = "Project Author <author@project.test>"
	if got := f.git("log", "-1", "--format=%an <%ae>|%cn <%ce>", "main"); got != ident+"|"+ident {
		t.Fatalf("result commit identity: %s", got)
	}
}

// Behavior 25: two pieces have their changes applied together to the remote base branch.
func TestPiecesFinishTogether(t *testing.T) {
	t.Parallel()
	t.Run("token limit", checkParallelLimit)
	f := newTask(t)
	origin := f.remote()
	f.coord = turns(respond(call("spawn", "description", "write chapter one"), call("spawn", "description", "write chapter two"), call("wait"), call("wait"), call("propose_done", "reason", "both chapters ready")))
	// Both pieces are in flight. Each response contributes one independent file.
	f.impl = turns(respond(write("one.txt", "chapter one"), done()), respond(write("two.txt", "chapter two"), done()))
	f.finish()
	landed := f.result().Commit
	if head := f.gitAt(origin, "rev-parse", "refs/heads/"+f.task.Base); landed == "" || head != landed {
		t.Fatalf("remote %s tip %s, applied commit %s", f.task.Base, head, landed)
	}
	for _, part := range []string{"one", "two"} {
		if got := f.gitAt(origin, "show", f.task.Base+":"+part+".txt"); got != "chapter "+part {
			t.Fatal(got)
		}
	}
}

// Behavior 35: a rejected push is checked against the new remote base before applying changes.
func TestLandingOnAdvancedRemote(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"updated definition", "removed definition"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkAdvancedRemote(t, name == "removed definition")
		})
	}
}

func checkAdvancedRemote(t *testing.T, removeDefinition bool) {
	t.Helper()
	f := newTask(t)
	origin := f.remote()
	peer := filepath.Join(f.root, "peer")
	f.gitAt(f.root, "clone", "--local", origin, peer)
	testdir.Write(t, filepath.Join(peer, "peer.txt"), "peer")
	// The peer requires a fresh candidate check before accepting a second push.
	verified := filepath.ToSlash(filepath.Join(f.root, "candidate-checked"))
	check := fmt.Sprintf("if test -f peer.txt && test -f document.txt; then echo checked > %q; fi", verified)
	if removeDefinition {
		f.gitAt(peer, "rm", "theora.gate.json")
	} else {
		testdir.WriteJSON(t, filepath.Join(peer, "theora.gate.json"), map[string]any{"checks": []any{map[string]string{"run": check}}})
	}
	f.gitAt(peer, "add", ".")
	f.gitAt(peer, "commit", "-m", "peer change")
	ahead := f.gitAt(peer, "rev-parse", "HEAD")
	f.gitAt(peer, "push", "origin", "HEAD:refs/heads/next")
	hooks := filepath.Join(f.root, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooks, "pre-push")
	guard := fmt.Sprintf("#!/bin/sh\nif test \"$(git --git-dir=\"$2\" rev-parse main)\" = \"$(git --git-dir=\"$2\" rev-parse next)\"; then test -f '%s'; else git --git-dir=\"$2\" update-ref refs/heads/main refs/heads/next; fi\n", strings.ReplaceAll(filepath.ToSlash(verified), "'", "'\\''"))
	if err := testdir.WriteProgram(hook, []byte(guard)); err != nil {
		t.Fatal(err)
	}
	f.git("config", "core.hooksPath", hooks)
	if removeDefinition {
		if err := f.run(); err == nil || !strings.Contains(err.Error(), "base에 검사 정의가 없음") || f.result().Reason != "error" {
			t.Fatalf("removed definition should stop catch-up: %v\n%s", err, f.log.String())
		}
		if head := f.gitAt(origin, "rev-parse", "main"); head != ahead {
			t.Fatalf("Task published over the advanced base: %s", head)
		}
		return
	}
	f.finish()
	commit := f.result().Commit
	if commit == "" || f.gitAt(origin, "rev-parse", "main") != commit || f.gitAt(origin, "rev-parse", "main^") != ahead || f.gitAt(origin, "show", "main:document.txt") != "ready" {
		t.Fatalf("remote result %q", commit)
	}
}

// Behavior 36: applying changes preserves human changes and reports the backup for a staging conflict.
func TestLandingPreservesHumanChanges(t *testing.T) {
	t.Parallel()
	for _, conflict := range []bool{false, true} {
		name := "independent"
		if conflict {
			name = "staging conflict"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTask(t)
			file := filepath.Join(f.task.Repo, "base.txt")
			long := longName(f.task.Repo)
			testdir.Write(t, filepath.Join(f.task.Repo, filepath.FromSlash(long)), "long base\n")
			f.git("add", long)
			f.git("commit", "-m", "long base", "--", long)
			testdir.Write(t, file, "prepared\n")
			f.git("add", "base.txt")
			if conflict {
				testdir.Write(t, file, "base\n")
				f.impl = turns(respond(write("base.txt", "published\n"), done()))
			} else {
				testdir.Write(t, file, "draft\n")
				f.impl = turns(respond(write("document.txt", "ready"), write(long, "long result\n"), done()))
			}
			f.finish()
			if !conflict {
				landed, err := os.ReadFile(filepath.Join(f.task.Repo, filepath.FromSlash(long)))
				if f.git("show", ":base.txt") != "prepared" || f.file("base.txt") != "draft\n" || err != nil || string(landed) != "long result\n" {
					t.Fatalf("human index or working copy lost, applied %q (%v)\n%s", landed, err, f.log.String())
				}
				checkLongCopy(t, f.result().Dir, long)
				return
			}
			result := f.result()
			backup := result.Backup
			if backup == "" || !strings.Contains(f.log.String(), backup) || f.file("base.txt") != "published\n" {
				t.Fatalf("staging recovery: %s", f.log.String())
			}
			archive := filepath.Join(filepath.Dir(filepath.Dir(result.Dir)), "internal.git")
			if history := f.gitAt(archive, "log", "--full-history", "--root", "-p", backup, "--", "base.txt"); !strings.Contains(history, "+prepared") {
				t.Fatal("the announced backup lost the staged text")
			}
		})
	}
}

// longName is a project file path that fits Windows' 259-character limit in the
// project but not in the copies made when applying changes in the Task's own, deeper folders.
func longName(repo string) string {
	const limit, room = 259, 20 // room keeps the project's directories clear of Git's shorter directory limit
	size := limit - room - len(repo) - len("/")
	name := "drafts"
	for len(name)+2 <= size {
		name += "/" + strings.Repeat("d", min(50, size-len(name)-1))
	}
	return name
}

// checkLongCopy confirms the premise: the file copied while applying changes passed the limit.
func checkLongCopy(t *testing.T, run, name string) {
	t.Helper()
	if copied := len(run) + len("/reapply-0000000000/files/") + len(name); copied <= 259 {
		t.Fatalf("the Task folder copy of %s is only %d characters", name, copied)
	}
}

// Behavior 37: restoring remote write access lets the same Task apply its pending changes. It waits while the repository
// has a setting that a model could have written and that could give a password away or name a program. A hook that a model could have set in
// the repository that receives it on this PC does not run, however the address names that repository.
func TestLandingAfterWriteAccessReturns(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	origin := f.remote()
	address := filepath.VolumeName(origin) + "../" + filepath.Base(origin) // From the drive's current folder on.
	if runtime.GOOS != "windows" {
		link := filepath.Join(testdir.New(t), "link")
		if err := os.Symlink(f.task.Repo, link); err != nil {
			t.Fatal(err)
		}
		address = link + "/../" + filepath.Base(origin)
	}
	f.git("config", "remote.origin.url", address)
	f.gitAt(origin, "config", "receive.hideRefs", "refs/heads/main")
	if err := f.run(); err == nil {
		t.Fatal("changes were unexpectedly applied")
	}
	status := f.command(true, "status", f.task.ID)
	for _, output := range []string{f.log.String(), status} {
		if !strings.Contains(output, "반영 실패") || strings.Contains(output, "landing_failed") {
			t.Fatalf("expected a readable failure in the Task output:\n%s", output)
		}
	}
	candidate := f.result().Commit
	if !strings.Contains(status, "commit "+candidate+", 전송 거절") {
		t.Fatalf("expected the candidate and rejected push for retry:\n%s", status)
	}
	f.gitAt(origin, "config", "--unset", "receive.hideRefs")
	folders := filepath.Join(f.opts.Home, "data", "sandbox-folders.json")
	testdir.WriteJSON(t, folders, map[string][]string{fileio.NormalizedPath(f.task.Repo): {}})
	for _, setting := range [][2]string{{"credential.trace", filepath.Join(f.task.Repo, "passwords.txt")}, {"diff.tool", "../../script"}, {"core.fsmonitor", "08"}} {
		f.git("config", setting[0], setting[1])
		if err := f.run(); err == nil || !strings.Contains(err.Error(), setting[0]) {
			t.Fatalf("a setting that a model could have written was taken: %v", err)
		}
		f.git("config", "--unset", setting[0])
	}
	ran := filepath.Join(f.root, "ran")
	hooks := testdir.New(t)
	if err := testdir.WriteProgram(filepath.Join(hooks, "pre-receive"), []byte("#!/bin/sh\necho ran > '"+filepath.ToSlash(ran)+"'\n")); err != nil {
		t.Fatal(err)
	}
	f.gitAt(origin, "config", "core.hooksPath", hooks)
	testdir.WriteJSON(t, folders, map[string][]string{fileio.NormalizedPath(origin): {}})
	f.finish()
	if remote := f.gitAt(origin, "rev-parse", "main"); remote != candidate {
		t.Fatalf("remote %s, pending commit %s", remote, candidate)
	}
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a hook that a model could have written ran: %v", err)
	}
	if !strings.Contains(f.log.String(), hooks) {
		t.Fatalf("the result does not name the hooks it left out:\n%s", f.log.String())
	}
}

// Behavior 94: starting a Task names the registered base branch that has disappeared,
// a missing Git identity for its result commit, and a base that uses Git LFS.
func TestMissingBaseBranch(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.register()
	f.git("branch", "-m", "renamed")
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("run: %v", err)
	}
	f.git("branch", "-m", "main")
	f.git("config", "--unset", "user.name")
	f.coord = func(*http.Request, codex.Request) (codex.Response, error) {
		t.Error("model work started without an identity for the result commit")
		return codex.Response{}, errors.New("unexpected model request")
	}
	if err := f.run(); err == nil || !strings.Contains(f.result().Detail, "git -C \""+f.task.Repo+"\" config") || !strings.Contains(f.result().Detail, "user.name") {
		t.Fatalf("missing identity: %v\n%s", err, f.log.String())
	}
	f.git("config", "user.name", "Fixture")
	attributes := filepath.Join(f.task.Repo, "assets", ".gitattributes")
	testdir.Write(t, attributes, "*.psd filter=lfs diff=lfs merge=lfs -text\n")
	f.git("add", "assets")
	f.git("commit", "-m", "Track artwork with LFS")
	if err := f.run(); err == nil || !strings.Contains(f.result().Detail, "Git LFS") || !strings.Contains(f.result().Detail, "assets/.gitattributes") {
		t.Fatalf("LFS base: %v\n%s", err, f.log.String())
	}
}

// A failed update of the local branch must undo the checkout and index.
func TestLandingRejectedLocalUpdate(t *testing.T) {
	t.Parallel()
	f := conflictTask(t, write("document.txt", "ready"))
	f.coord = turns(gatePropose(call("propose_done", "reason", "published", "check_conflict", conflictClaim)))
	review := gateRecord(&f.review)
	hooks := testdir.New(t)
	if err := testdir.WriteProgram(filepath.Join(hooks, "reference-transaction"), []byte("#!/bin/sh\nif test \"$1\" = prepared && grep -q ' refs/heads/main$'; then exit 1; fi\nexit 0\n")); err != nil {
		t.Fatal(err)
	}
	f.git("config", "core.hooksPath", hooks)
	before := f.git("rev-parse", "HEAD")
	if err := f.run(); err == nil {
		t.Fatal("local update unexpectedly succeeded")
	}
	if head, status := f.git("rev-parse", "HEAD"), f.git("status", "--porcelain"); head != before || status != "" {
		t.Fatalf("checkout after failed update: %s, %s", head, status)
	}
	// A new base while changes are pending requires a fresh conflict review.
	f.git("config", "--unset", "core.hooksPath")
	testdir.Write(t, filepath.Join(f.task.Repo, "peer.txt"), "peer")
	f.git("add", "peer.txt")
	f.git("commit", "-m", "Advance the base before resuming")
	f.finish()
	requests := review()
	if len(requests) != 2 || gateEvidenceFor(t, requests[1:]).CheckConflict != conflictClaim ||
		f.result().Round != 2 || f.git("show", "main:document.txt") != "ready" || f.git("show", "main:peer.txt") != "peer" {
		t.Fatalf("expected a new review before applying changes to the advanced base:\n%s", f.log.String())
	}
}

func checkParallelLimit(t *testing.T) {
	f := newTask(t)
	f.task.Controls = []byte(`{"max_tokens":10}`)
	f.coord = turns(respond(call("spawn", "description", "one"), call("spawn", "description", "two"), call("wait"), call("wait"), call("propose_done", "reason", "done")))
	both := make(chan struct{})
	var requests atomic.Int32
	f.impl = func(r *http.Request, q codex.Request) (codex.Response, error) {
		if requests.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(15 * time.Second):
			t.Error("parallel implementers did not overlap")
		}
		res := respond(call("read", "path", "base.txt"))
		res.Usage = codex.Usage{Input: 9, CachedInput: 1, Output: 2}
		return res, nil
	}
	f.finish()
	if got := f.result(); got.Reason != "token_limit" || got.Meter.Tokens != 20 || requests.Load() != 2 || got.Commit != "" {
		t.Fatalf("calls=%d result=%+v\n%s", requests.Load(), got, f.log.String())
	}
}
