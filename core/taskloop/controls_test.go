package taskloop_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func (f *taskFixture) command(success bool, args ...string) string {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), cliPath, args...)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+f.opts.Home, "HOME="+f.opts.Profile, "USERPROFILE="+f.opts.Profile)
	out, err := cmd.CombinedOutput()
	if (err == nil) != success {
		f.t.Fatalf("%v: %v %s", args, err, out)
	}
	return string(out)
}
func (f *taskFixture) candidate() (string, []map[string]string) {
	f.t.Helper()
	var view struct {
		Review struct{ ID string }
		Diffs  []map[string]string
	}
	raw := f.command(true, "task", "diff", f.task.ID)
	if json.Unmarshal([]byte(raw), &view) != nil || view.Review.ID == "" || len(view.Diffs) == 0 {
		f.t.Fatal(raw)
	}
	return view.Review.ID, view.Diffs
}

func TestReviewBeforeLanding(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.task.Repo, "remove.txt"), "gone")
	testdir.Write(t, filepath.Join(f.task.Repo, "change.txt"), "before")
	testdir.Write(t, filepath.Join(f.task.Repo, "script.txt"), "before")
	f.git("add", ".")
	f.git("update-index", "--chmod=+x", "change.txt")
	f.git("commit", "-m", "initial")
	origin := f.remote()
	peer := filepath.Join(f.root, "peer")
	f.gitAt(f.root, "clone", "--local", origin, peer)
	testdir.Write(t, filepath.Join(peer, "remote.txt"), "peer")
	f.gitAt(peer, "add", ".")
	f.gitAt(peer, "update-index", "--chmod=+x", "script.txt")
	f.gitAt(peer, "-c", "user.name=Peer", "-c", "user.email=p@example.org", "commit", "-m", "peer")
	f.gitAt(peer, "push", "origin", "main")
	testdir.Write(t, filepath.Join(f.task.Repo, "local.txt"), "local")
	f.git("add", "local.txt")
	f.git("commit", "-m", "local")
	f.impl = turns(respond(call("shell", "command", `node -e "const fs=require('fs');fs.renameSync('base.txt','renamed.txt');fs.unlinkSync('remove.txt')"`), write("change.txt", "after"), write("script.txt", "after"), write("document.txt", "ready"), done()))
	remoteBefore := f.gitAt(origin, "rev-parse", "main")
	old := f.git("rev-parse", "main")
	f.task.Controls = json.RawMessage(`{"landing_mode":"review"}`)
	f.finish()
	if f.result().Reason != "review_ready" || f.git("rev-parse", "main") != old || f.gitAt(origin, "rev-parse", "main") != remoteBefore {
		t.Fatal(f.log.String())
	}
	number, changes := f.candidate()
	if len(changes) != 3 || !strings.Contains(changes[0]["patch"], "renamed.txt") || !strings.Contains(changes[0]["patch"], "remove.txt") {
		t.Fatal(changes)
	}
	if f.run() == nil {
		t.Fatal("unexpected run")
	}
	f.command(false, "task", "apply", f.task.ID, "obsolete")
	f.command(true, "task", "apply", f.task.ID, number)
	landed := f.git("rev-parse", "main")
	if f.git("rev-parse", "main^1") != old || f.git("rev-parse", "main^2") != remoteBefore || landed == old || landed != f.gitAt(origin, "rev-parse", "main") {
		t.Fatal(landed)
	}
	if mode := f.git("ls-tree", "--format=%(objectmode)", landed, "script.txt"); mode != "100755" {
		t.Fatalf("the file that the remote made executable and the Task changed has mode %s", mode)
	}
	changes[0]["base"] = f.git("merge-tree", "--write-tree", old, remoteBefore)
	for _, change := range changes {
		if patch := f.git("diff", "--no-renames", "--binary", "--full-index", change["base"], landed, "--"); patch != strings.TrimSpace(change["patch"]) {
			t.Fatalf("%s vs %s", patch, change["patch"])
		}
	}
	f.command(false, "task", "discard", f.task.ID, number)
}

func TestTaskTrackedExclusion(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	testdir.Write(t, filepath.Join(f.task.Repo, "docs", "keep"), "keep")
	f.git("add", "docs")
	f.git("commit", "-m", "base")
	path := filepath.Join(f.root, "task.json")
	for _, ex := range []string{"docs/keep", "docs"} {
		f.task.Exclude = []string{ex}
		testdir.WriteJSON(t, path, f.task)
		if out := f.command(false, "task", "add", path); !strings.Contains(out, "docs/keep") {
			t.Fatal(out)
		}
	}
	f.task.Exclude = []string{"future"}
	f.register()
	testdir.Write(t, filepath.Join(f.task.Repo, "future", "new"), "tracked")
	f.git("add", "future")
	f.git("commit", "-m", "advanced")
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "future/new") {
		t.Fatal(err)
	}
	if f.git("show", "main:docs/keep") != "keep" {
		t.Fatal("tracked file removed")
	}
}

func TestTaskTokenLimit(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Controls = json.RawMessage(`{"max_tokens":7}`)
	reply := respond(call("propose_done", "reason", "done"))
	reply.Usage = codex.Usage{Input: 7, CachedInput: 4, Output: 4}
	f.coord = turns(reply)
	f.finish()
	if got := f.result(); got.Reason != "token_limit" || got.Meter.Tokens != 7 || got.Commit != "" {
		t.Fatalf("%+v %s", got, f.log.String())
	}
	price := `{"date":"2026-12-20","input":"1","cached_input":"0.5","cache_write":"1","output":"3"}`
	config := strings.Replace(settings, "{", `{"prices":{"openai/planner":`+price+`,"openai/review":`+price+`},`, 1)
	testdir.Write(t, filepath.Join(f.opts.Home, "config", "theora.json"), config)
	f.command(true, "task", "limits", f.task.ID, "--max-tokens", "100", "--max-cost-usd", "1")
	f.coord = turns(respond(call("propose_done", "reason", "done")))
	f.finish()
	if got := f.result(); got.Reason != "passed" || got.Meter.Tokens != 7 || got.Meter.Cost != "0.000017000000" {
		t.Fatal(got)
	}
	for _, out := range []string{f.log.String(), f.command(true, "status"), f.command(true, "status", f.task.ID)} {
		if !strings.Contains(out, "바꿀 것이 없었음") || strings.Contains(out, "반영됨") {
			t.Fatalf("expected no changes in Task output:\n%s", out)
		}
	}
}

func TestReviewMovement(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	origin := f.remote()
	alt := filepath.Join(f.root, "other.git")
	f.gitAt(f.root, "clone", "--bare", origin, alt)
	f.git("config", "remote.origin.pushurl", alt)
	testdir.Write(t, filepath.Join(f.opts.Home, "config", "theora.json"), strings.Replace(settings, "{", `{"task_defaults":{"landing_mode":"review"},`, 1))
	f.finish()
	first, _ := f.candidate()
	old := f.git("rev-parse", "main")
	f.git("remote", "add", "mirror", origin)
	f.git("config", "--add", "remote.mirror.pushurl", origin)
	f.git("config", "--add", "remote.mirror.pushurl", alt)
	f.git("config", "remote.origin.pushurl", "mirror")
	f.command(false, "task", "apply", f.task.ID, first)
	f.git("config", "remote.origin.pushurl", alt)
	f.git("config", "--add", "remote.origin.pushurl", origin)
	f.command(false, "task", "apply", f.task.ID, first)
	f.git("config", "--unset-all", "remote.origin.pushurl")
	f.command(false, "task", "apply", f.task.ID, first)
	if f.gitAt(alt, "rev-parse", "main") != old || f.gitAt(origin, "rev-parse", "main") != old {
		t.Fatal("unexpected push")
	}
	f.git("config", "remote.origin.pushurl", alt)
	// The place that origin is fetched from goes on alone, while what the repository holds is still what the other has.
	f.gitAt(origin, "update-ref", "refs/heads/main", f.gitAt(origin, "-c", "user.name=Peer", "-c", "user.email=p@example.org", "commit-tree", old+"^{tree}", "-p", old, "-m", "peer"))
	f.command(false, "task", "apply", f.task.ID, first)
	if f.gitAt(alt, "rev-parse", "main") != old {
		t.Fatal("pushed over a base that differs from the one that was fetched")
	}
	f.gitAt(origin, "update-ref", "refs/heads/main", old)
	f.git("commit", "--allow-empty", "-m", "moved")
	if same, _ := f.candidate(); same != first {
		t.Fatal("reading review invalidated approval")
	}
	f.command(false, "task", "apply", f.task.ID, first)
	if f.result().Reason != "review_stale" {
		t.Fatal(f.result())
	}
	f.finish()
	second, _ := f.candidate()
	if first == second || f.result().Reason != "review_ready" {
		t.Fatal(f.result())
	}
	f.command(false, "task", "discard", f.task.ID, first)
	f.command(true, "task", "discard", f.task.ID, second)
	if f.run() == nil || f.result().Reason != "discarded" {
		t.Fatal(f.result())
	}
	checkFinishedFiles(t, f.result().Dir)
}

func TestTaskMissingUsage(t *testing.T) {
	t.Parallel()
	for _, recoverable := range []bool{true, false} {
		t.Run(map[bool]string{true: "pending", false: "unknown"}[recoverable], func(t *testing.T) {
			t.Parallel()
			f := newTask(t)
			f.task.Controls = json.RawMessage(`{"max_tokens":100}`)
			var calls, queries atomic.Int32
			f.server = testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/responses/resp_meter" {
					if queries.Add(1) == 1 {
						w.WriteHeader(503)
						return
					}
					io.WriteString(w, `{"id":"resp_meter","status":"completed","usage":{"input_tokens":9,"output_tokens":8}}`)
					return
				}
				if r.Method != "POST" {
					w.WriteHeader(404)
					return
				}
				q, e := testdir.ReadModelRequest(r)
				if e != nil {
					t.Error(e)
					return
				}
				if testdir.IsProbe(q) {
					testdir.WriteModelResponse(t, w, testdir.Text("OK"))
					return
				}
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: "+`{"type":"response.completed","response":{"id":"`+map[bool]string{true: "resp_meter"}[recoverable]+`"}}`+"\n\n")
					return
				}
				if q.Model == "review" {
					testdir.WriteModelResponse(t, w, testdir.NoFindings())
					return
				}
				testdir.WriteModelResponse(t, w, respond(call("propose_done", "reason", "done")))
			})
			f.finish()
			result := f.result()
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
			if !recoverable {
				if result.Reason != "usage_unknown" || f.run() == nil {
					t.Fatal(result)
				}
				checkFinishedFiles(t, result.Dir)
				return
			}
			if result.Reason != "usage_pending" {
				t.Fatal(result)
			}
			f.command(true, "task", "limits", f.task.ID, "--max-tokens", "200")
			if err := f.run(); err == nil || calls.Load() != 1 {
				t.Fatal(err, calls.Load())
			}
			if _, err := os.Stat(filepath.Join(result.Dir, "export")); err != nil {
				t.Fatal(err)
			}
			f.finish()
			if got := f.result(); got.Reason != "passed" || got.Meter.Tokens != 17 || queries.Load() != 2 {
				t.Fatal(got, queries.Load())
			}
		})
	}
}
func TestTaskTimeLimit(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Controls = json.RawMessage(`{"max_seconds":3}`)
	testdir.Write(t, filepath.Join(f.task.Repo, "theora.gate.json"), `{"checks":[{"run":"node -e \"setTimeout(()=>{},30000)\""}]}`)
	f.git("commit", "-am", "slow check")
	f.finish()
	if got := f.result(); got.Reason != "time_limit" || got.Meter.Elapsed.Seconds() < 3 {
		t.Fatal(got)
	}
}

func TestReviewHookRejection(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	remote := f.remote()
	old := f.git("rev-parse", "main")
	f.task.Controls = []byte(`{"landing_mode":"review"}`)
	f.finish()
	id, _ := f.candidate()
	hooks := testdir.New(t)
	f.git("config", "core.hooksPath", hooks)
	path := filepath.Join(hooks, "pre-push")
	if err := testdir.WriteProgram(path, []byte("#!/bin/sh\nexit 1\n")); err != nil {
		t.Fatal(err)
	}
	f.command(false, "task", "apply", f.task.ID, id)
	if f.gitAt(remote, "rev-parse", "main") != old {
		t.Fatal("remote changed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.command(true, "task", "apply", f.task.ID, id)
	if f.gitAt(remote, "rev-parse", "main") == old {
		t.Fatal("retry did not publish")
	}
}

func TestReviewPatchBytes(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Controls = []byte(`{"landing_mode":"review"}`)
	testdir.Write(t, filepath.Join(f.task.Repo, "note.txt"), "draft\xff\n")
	f.git("add", "note.txt")
	f.git("commit", "-m", "add non-UTF-8 text")
	f.impl = turns(respond(write("note.txt", "ready\n"), done()))
	f.finish()
	id, diffs := f.candidate()
	data, err := base64.StdEncoding.DecodeString(diffs[0]["patch_base64"])
	if err != nil || !bytes.Contains(data, []byte("draft\xff")) || diffs[0]["warning"] == "" {
		t.Fatal(diffs, err)
	}
	f.command(true, "task", "apply", f.task.ID, id)
	if !bytes.Equal(data, append([]byte(f.git("diff", "--binary", "--full-index", "--no-renames", "HEAD^", "HEAD")), '\n')) {
		t.Fatal("patch lost bytes")
	}
}

func TestUsageAfterPush(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	remote := f.remote()
	old := f.git("rev-parse", "main")
	testdir.Write(t, filepath.Join(f.task.Repo, "base.txt"), "personal\n")
	f.task.Controls = []byte(`{"max_tokens":100}`)
	f.impl = turns(respond(write("base.txt", "published\n"), done()))
	var queries, authors atomic.Int32
	model := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{"planner": f.coord, "review": f.review, "author": f.impl}))
	f.server = testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/responses/resp_conflict" {
			if queries.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, `{"id":"resp_conflict","status":"completed","usage":{"input_tokens":7,"output_tokens":4}}`)
			return
		}
		if r.Method == "POST" {
			q, e := testdir.ReadModelRequest(r)
			if e != nil {
				t.Error(e)
				return
			}
			if !testdir.IsProbe(q) && q.Model == "author" && authors.Add(1) > 1 {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: "+`{"type":"response.completed","response":{"id":"resp_conflict"}}`+"\n\n")
				return
			}
		}
		model(w, r)
	})
	f.finish()
	pushed := f.gitAt(remote, "rev-parse", "main")
	if got := f.result(); pushed == old || got.Reason != "usage_pending" || got.Commit != pushed || f.file("base.txt") != "personal\n" {
		t.Fatalf("%+v %s", got, f.log.String())
	}
	f.git("remote", "remove", "origin")
	if err := f.run(); err == nil || f.result().Commit != pushed || f.result().Reason != "usage_pending" {
		t.Fatal(err, f.result())
	}
	f.finish()
	if got := f.result(); got.Reason != "passed" || got.Commit != pushed || got.Meter.Tokens != 11 || queries.Load() != 2 || authors.Load() != 2 || f.git("rev-parse", "main") != old {
		t.Fatalf("%+v %s", got, f.log.String())
	}
	checkFinishedFiles(t, f.result().Dir)
}
