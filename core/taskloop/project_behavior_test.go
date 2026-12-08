package taskloop_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 24: local settings influence the published file and stay out of its commit.
func TestLocalSettingsStayLocal(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.task.Repo, "language.local"), "welsh\n")
	copySetting := "cat language.local > language.txt"
	if runtime.GOOS == "windows" {
		copySetting = "type language.local > language.txt"
	}
	f.impl = turns(respond(call("shell", "command", copySetting), done()))
	f.finish()
	if got := f.git("show", "main:language.txt"); got != "welsh" {
		t.Fatal(got)
	}
	if files := f.git("ls-tree", "--name-only", "main", "language.local"); files != "" {
		t.Fatalf("local config published: %s", files)
	}
}

// Behavior 25: two pieces land their completed files together on the remote base branch.
func TestPiecesFinishTogether(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	origin := f.remote()
	f.coord = turns(respond(call("spawn", "description", "write chapter one"), call("spawn", "description", "write chapter two"), call("wait"), call("wait"), call("propose_done", "reason", "both chapters ready")))
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		for _, part := range []string{"one", "two"} {
			for _, item := range q.Items {
				if strings.Contains(item.Text, "write chapter "+part) {
					return respond(write(part+".txt", "chapter "+part), done()), nil
				}
			}
		}
		return codex.Response{}, errors.New("unknown chapter")
	}
	f.finish()
	landed := f.result().Commit
	if head := f.gitAt(origin, "rev-parse", "refs/heads/"+f.task.Base); landed == "" || head != landed {
		t.Fatalf("remote %s tip %s, landed commit %s", f.task.Base, head, landed)
	}
	for _, part := range []string{"one", "two"} {
		if got := f.gitAt(origin, "show", f.task.Base+":"+part+".txt"); got != "chapter "+part {
			t.Fatal(got)
		}
	}
}

// Behavior 35: a rejected push is checked against the new remote base before landing.
func TestLandingOnAdvancedRemote(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	origin := f.remote()
	peer := filepath.Join(f.root, "peer")
	f.gitAt(f.root, "clone", "--local", origin, peer)
	testdir.Write(t, filepath.Join(peer, "peer.txt"), "peer")
	// The peer requires a fresh candidate check before accepting a second push.
	verified := filepath.Join(f.root, "candidate-checked")
	check := fmt.Sprintf("if test -f peer.txt && test -f document.txt; then echo checked > %q; fi", verified)
	if runtime.GOOS == "windows" {
		check = fmt.Sprintf("if exist peer.txt if exist document.txt echo checked > \"%s\"", verified)
	}
	definition, err := json.Marshal(map[string]any{"checks": []any{map[string]string{"run": check}}})
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(peer, "theora.gate.json"), string(definition))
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
	if err := os.WriteFile(hook, []byte(guard), 0700); err != nil {
		t.Fatal(err)
	}
	f.git("config", "core.hooksPath", hooks)
	f.finish()
	commit := f.result().Commit
	if commit == "" || f.gitAt(origin, "rev-parse", "main") != commit || f.gitAt(origin, "rev-parse", "main^") != ahead || f.gitAt(origin, "show", "main:document.txt") != "ready" {
		t.Fatalf("remote landing %q", commit)
	}
}

// Behavior 36: landing preserves human changes and reports the backup for a staging conflict.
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
			testdir.Write(t, file, "prepared\n")
			f.git("add", "base.txt")
			if conflict {
				testdir.Write(t, file, "base\n")
				f.impl = turns(respond(write("base.txt", "published\n"), done()))
			} else {
				testdir.Write(t, file, "draft\n")
			}
			f.finish()
			if !conflict {
				if f.git("show", ":base.txt") != "prepared" || f.file("base.txt") != "draft\n" {
					t.Fatal("human index or working copy lost")
				}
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

// Behavior 37: restoring remote write access lets the same Task finish its pending landing.
func TestLandingAfterWriteAccessReturns(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	origin := f.remote()
	f.gitAt(origin, "config", "receive.hideRefs", "refs/heads/main")
	if err := f.run(); err == nil {
		t.Fatal("landing unexpectedly succeeded")
	}
	candidate := f.result().Commit
	if candidate == "" {
		t.Fatal("missing candidate for retry")
	}
	f.gitAt(origin, "config", "--unset", "receive.hideRefs")
	f.finish()
	if remote := f.gitAt(origin, "rev-parse", "main"); remote != candidate {
		t.Fatalf("remote %s, pending commit %s", remote, candidate)
	}
}

// Behavior 38: a Task generates and lands a usable gate definition when the project has none.
func TestProjectReceivesGateDefinition(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.git("rm", "theora.gate.json")
	f.git("commit", "-m", "remove gate")
	def := call("report", "status", "done", "summary", `{"prepare":[],"checks":[{"run":"echo reviewed","paths":["."]}]}`)
	impl := f.impl
	f.impl = func(r *http.Request, q codex.Request) (codex.Response, error) {
		if strings.Contains(q.Instructions, "gate") && strings.Contains(q.Instructions, "paths") {
			return respond(def), nil
		}
		return impl(r, q)
	}
	f.finish()
	var definition struct{ Checks []struct{ Run string } }
	if err := json.Unmarshal([]byte(f.git("show", "main:theora.gate.json")), &definition); err != nil {
		t.Fatal(err)
	}
	if len(definition.Checks) == 0 {
		t.Fatal("landed definition has no checks")
	}
	command := definition.Checks[0].Run
	shell, option := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, option = "cmd.exe", "/c"
	}
	check := exec.CommandContext(t.Context(), shell, option, command)
	check.Dir = f.task.Repo
	if output, err := check.CombinedOutput(); err != nil || strings.TrimSpace(string(output)) != "reviewed" {
		t.Fatalf("landed check %q: %s (%v)", command, output, err)
	}
}

// Behavior 94: starting a Task names the registered base branch that has disappeared.
func TestMissingBaseBranch(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.register()
	f.git("branch", "-m", "renamed")
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("run: %v", err)
	}
}
