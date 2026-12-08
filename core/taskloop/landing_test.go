package taskloop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func fakeOrigin(t *testing.T, g taskloop.Task) string {
	t.Helper()
	root := filepath.Dir(g.Repo)
	origin := filepath.Join(root, "origin.git")
	git(t, root, "init", "--bare", "--template=", "-b", g.Base, origin)
	git(t, g.Repo, "remote", "add", "origin", origin)
	git(t, g.Repo, "push", "origin", g.Base)
	return origin
}

func writeAndPass(p *script, path, contents string) {
	p.turns = []codex.Response{reply(write(path, contents), report("done", "ready")), reply(reviewPass())}
}

func runPassed(t *testing.T, g taskloop.Task, o options) taskloop.Result {
	t.Helper()
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" || res.Commit == "" {
		t.Fatalf("landing %+v: %v", res, err)
	}
	return res
}

func checkLandingRecord(t *testing.T, g taskloop.Task, res taskloop.Result) {
	t.Helper()
	var commit, push, worktree, backup string
	err := taskDB(t).QueryRow(`select commit_hash, push_result, worktree_action, coalesce(backup_snapshot,'') from landings where task_id=? and base_branch=?`, g.ID, g.Base).Scan(&commit, &push, &worktree, &backup)
	if err != nil || commit != res.Commit || push == "" || push != res.Push || worktree == "" || worktree != res.Worktree || backup != res.Backup {
		t.Fatalf("landing receipt [%s %s %s %s] vs %+v: %v", commit, push, worktree, backup, res, err)
	}
	saved := evidence(t, res.Dir, "result.json")
	if saved["commit"] != commit || saved["reason"] != res.Reason || saved["push"] != push || saved["worktree"] != worktree || (backup != "" && saved["backup"] != backup) || saved["branch"] != nil {
		t.Fatalf("result.json %+v", saved)
	}
}

func TestLandingUpdatesBaseWorktreeAndOrigin(t *testing.T) {
	t.Parallel()
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	put(t, filepath.Join(g.Repo, ".gitattributes"), "result filter=landingtest\nlines.txt text eol=crlf\n")
	git(t, g.Repo, "add", ".gitattributes")
	git(t, g.Repo, "commit", "-m", "checkout filters")
	git(t, g.Repo, "config", "filter.landingtest.smudge", "sed s/landed/checked-out/g")
	git(t, g.Repo, "config", "filter.landingtest.clean", "sed s/checked-out/landed/g")
	origin := fakeOrigin(t, g)
	git(t, g.Repo, "switch", "-c", "other")
	work := filepath.Join(root, "checked out base")
	git(t, g.Repo, "worktree", "add", work, g.Base)
	put(t, filepath.Join(work, "local.tmp"), "ignored")
	hooks := filepath.Join(root, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.ToSlash(filepath.Join(root, "hook-log"))
	for _, name := range []string{"pre-push", "post-merge"} {
		putExecutable(t, filepath.Join(hooks, name), "#!/bin/sh\necho \""+name+" $GIT_TERMINAL_PROMPT\" >> '"+log+"'\n")
	}
	git(t, g.Repo, "config", "core.hooksPath", hooks)
	p.turns = []codex.Response{reply(write("result", "landed\n"), write("lines.txt", "one\ntwo\n"), report("done", "ready")), reply(reviewPass())}
	res := runPassed(t, g, o)
	checkLandingRecord(t, g, res)
	checkLandingDecision(t, g, res)
	if got := get(t, work, "local.tmp"); got != "ignored" || res.Backup != "" || res.Worktree != "갱신" {
		t.Fatalf("ignored-only landing: local.tmp=%q backup=%q worktree=%q", got, res.Backup, res.Worktree)
	}
	if git(t, origin, "rev-parse", g.Base) != res.Commit || git(t, work, "rev-parse", "HEAD") != res.Commit || strings.TrimSpace(get(t, work, "result")) != "checked-out" || get(t, work, "lines.txt") != "one\r\ntwo\r\n" || git(t, origin, "show", res.Commit+":result") != "landed" {
		t.Fatalf("origin=%s HEAD=%s worktree=%q blob=%q result=%+v", git(t, origin, "rev-parse", g.Base), git(t, work, "rev-parse", "HEAD"), get(t, work, "result"), git(t, origin, "show", res.Commit+":result"), res)
	}
	checkAbsent(t, g.Repo, "result")
	if got := strings.Fields(get(t, root, "hook-log")); strings.Join(got, " ") != "pre-push 0 post-merge 0" {
		t.Fatal("user Git hooks and prompt environment", got)
	}
	if refs := git(t, g.Repo, "for-each-ref", "--format=%(refname)", "refs/heads/theora"); refs != "" {
		t.Fatal("unexpected branch", refs)
	}
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("expected already landed error", err)
	}
}

func checkLandingDecision(t *testing.T, g taskloop.Task, res taskloop.Result) {
	t.Helper()
	var note string
	if err := taskDB(t).QueryRow("select choice from decisions where task_id=? and kind='landing'", g.ID).Scan(&note); err != nil {
		t.Fatal(err)
	}
	for _, fact := range []string{res.Commit, "push", "성공", "실제 폴더", res.Worktree} {
		if strings.Count(note, fact) != 1 {
			t.Errorf("landing decision %q, expected %q once", note, fact)
		}
	}
	if strings.Contains(note, "백업") {
		t.Errorf("empty backup in %q", note)
	}
}

func TestLandingPushFailureAndResume(t *testing.T) {
	t.Parallel()
	for _, alreadyPushed := range []bool{false, true} {
		t.Run(fmt.Sprintf("pushed-before-restart=%t", alreadyPushed), func(t *testing.T) {
			t.Parallel()
			checkPushResume(t, alreadyPushed, false)
		})
	}
	t.Run("design changed after passing", func(t *testing.T) {
		t.Parallel()
		checkPushResume(t, false, true)
	})
}

func checkPushResume(t *testing.T, alreadyPushed, changeDesign bool) {
	t.Helper()
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	if changeDesign {
		g.Design = []string{"design.md"}
		put(t, filepath.Join(g.Repo, "design.md"), "first registered design")
		addTask(t, &g, o)
	}
	origin := fakeOrigin(t, g)
	base := git(t, g.Repo, "rev-parse", "HEAD")
	git(t, g.Repo, "remote", "set-url", "origin", filepath.Join(root, "missing"))
	writeAndPass(p, "result", "reviewed")
	first, err := run(t.Context(), g.ID, o)
	if first.Reason != "landing_failed" || first.Commit == "" || git(t, g.Repo, "rev-parse", g.Base) != base {
		t.Fatalf("failed push %+v, %v", first, err)
	}
	internal := filepath.Join(filepath.Dir(filepath.Dir(first.Dir)), "internal.git")
	if git(t, internal, "show", first.Commit+":result") != "reviewed" {
		t.Fatal("failed landing commit missing")
	}
	checkAbsent(t, g.Repo, "result")
	git(t, g.Repo, "remote", "set-url", "origin", origin)
	if alreadyPushed {
		// The remote update succeeded but the harness never recorded its reply.
		git(t, g.Repo, "push", "origin", first.Commit+":refs/heads/"+g.Base)
		hooks := filepath.Join(root, "hooks")
		if err := os.Mkdir(hooks, 0700); err != nil {
			t.Fatal(err)
		}
		putExecutable(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\nexit 1\n")
		git(t, g.Repo, "config", "core.hooksPath", hooks)
	}
	if changeDesign {
		reviewNewDesignBeforeLanding(t, g, o, first.Round)
		return
	}
	empty := &script{}
	o.Implementer, o.Reviewer, o.Orchestrator = empty, empty, empty
	res := runPassed(t, g, o)
	checkLandingRecord(t, g, res)
	if len(empty.requests) != 0 || res.Commit != first.Commit || res.Round != first.Round || git(t, origin, "rev-parse", g.Base) != res.Commit {
		t.Fatalf("retried failed landing %+v -> %+v, calls %d", first, res, len(empty.requests))
	}
}

func reviewNewDesignBeforeLanding(t *testing.T, g taskloop.Task, o options, previousRound int) {
	t.Helper()
	put(t, filepath.Join(g.Repo, "design.md"), "updated before landing")
	addTask(t, &g, o)
	o.Orchestrator = &script{turns: []codex.Response{reply(propose())}}
	reviewer := &script{turns: []codex.Response{reply(reviewPass())}}
	o.Reviewer = reviewer
	res := runPassed(t, g, o)
	if res.Round <= previousRound || len(reviewer.requests) != 1 || !strings.Contains(reviewer.requests[0].Items[0].Text, "updated before landing") {
		t.Fatal("landing did not review the updated design", res)
	}
}

func TestLandingPreservesPartialStaging(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, ".gitignore"), "*.tmp\nignored-folder/\n")
	git(t, g.Repo, "commit", "-am", "ignore generated folder")
	if err := os.Mkdir(filepath.Join(g.Repo, "ignored-folder"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(g.Repo, "ignored-folder", "artifact"), "keep out of backup")
	if err := os.Mkdir(filepath.Join(g.Repo, "settings"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(g.Repo, "settings", "local.tmp"), "nested ignored file")
	put(t, filepath.Join(g.Repo, "base"), "staged version")
	git(t, g.Repo, "add", "base")
	staged := git(t, g.Repo, "rev-parse", ":base")
	put(t, filepath.Join(g.Repo, "base"), "worktree version")
	put(t, filepath.Join(g.Repo, "notes"), "untracked")
	put(t, filepath.Join(g.Repo, "local.tmp"), "ignored")
	writeAndPass(p, "result", "landed")
	res := runPassed(t, g, o)
	checkLandingRecord(t, g, res)
	if res.Backup == "" || git(t, g.Repo, "show", ":base") != "staged version" || get(t, g.Repo, "base") != "worktree version" || get(t, g.Repo, "result") != "landed" {
		t.Fatalf("partial staging lost: %+v", res)
	}
	checkBackupFiles(t, res, staged)
	if get(t, g.Repo, "notes") != "untracked" || get(t, g.Repo, "local.tmp") != "ignored" || git(t, g.Repo, "show", "HEAD:base") != "base" || git(t, g.Repo, "rev-parse", "HEAD") != res.Commit {
		t.Fatal("work was lost or committed during landing")
	}
}

func TestLandingIndexOnlyConflictKeepsStagedBlob(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, "base"), "staged only")
	git(t, g.Repo, "add", "base")
	staged := git(t, g.Repo, "rev-parse", ":base")
	put(t, filepath.Join(g.Repo, "base"), "base")
	writeAndPass(p, "base", "landed")
	res := runPassed(t, g, o)
	if res.Backup == "" || get(t, g.Repo, "base") != "landed" || git(t, g.Repo, "show", ":base") != "landed" {
		t.Fatal("failed to apply the worktree after a staging conflict", res)
	}
	internal := filepath.Join(filepath.Dir(filepath.Dir(res.Dir)), "internal.git")
	if !strings.Contains(git(t, internal, "rev-list", "--objects", res.Backup), staged) {
		t.Fatal("staged content is unreachable from the backup")
	}
	var notice string
	if err := taskDB(t).QueryRow(`select group_concat(choice || ' ' || reason,' ') from decisions where task_id=?`, g.ID).Scan(&notice); err != nil || !strings.Contains(notice, res.Backup) {
		t.Fatal("missing backup notice", notice, err)
	}
}

func TestLandingDivergedBasesWithGeneratedGate(t *testing.T) {
	t.Parallel()
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprintf("origin-gate=%t", external), func(t *testing.T) {
			t.Parallel()
			root := testdir.New(t)
			g, o, p := fixture(t, root)
			git(t, g.Repo, "rm", gate.Filename)
			git(t, g.Repo, "commit", "-m", "remove gate")
			origin := fakeOrigin(t, g)
			peer := filepath.Join(root, "peer")
			git(t, root, "clone", "--local", origin, peer)
			if !external {
				git(t, peer, "checkout", "--orphan", "remote-root")
			}
			put(t, filepath.Join(peer, "remote-file"), "remote")
			git(t, peer, "add", "remote-file")
			if external {
				put(t, filepath.Join(peer, gate.Filename), `{"checks":[{"run":"echo origin-gate"}]}`)
				git(t, peer, "add", gate.Filename)
			}
			git(t, peer, "commit", "-m", "remote changes")
			git(t, peer, "push", "--force", "origin", "HEAD:refs/heads/"+g.Base)
			remote := git(t, peer, "rev-parse", "HEAD")
			put(t, filepath.Join(g.Repo, "local-file"), "local")
			git(t, g.Repo, "add", "local-file")
			git(t, g.Repo, "commit", "-m", "local changes")
			local := git(t, g.Repo, "rev-parse", g.Base)
			p.turns = []codex.Response{reply(report("done", `{"checks":[{"run":"echo generated-gate"}]}`)), reply(write("result", "merged"), report("done", "ready"))}
			reviewer := &script{turns: []codex.Response{reply(reviewPass())}}
			o.Reviewer = reviewer
			res := runPassed(t, g, o)
			lowest, command := res.Commit+"^", "echo generated-gate"
			if external {
				lowest, command = res.Commit, "echo origin-gate"
			}
			if got := git(t, g.Repo, "show", "-s", "--format=%P", lowest); got != local+" "+remote {
				t.Fatalf("lowest landing commit parents %q, want %s %s", got, local, remote)
			}
			if git(t, origin, "rev-parse", g.Base) != res.Commit || get(t, g.Repo, "local-file") != "local" || get(t, g.Repo, "remote-file") != "remote" {
				t.Fatal("divergent history was lost")
			}
			v := gateResults(t)
			_, patch, ok := strings.Cut(messages(reviewer.requests[0]), "# Base to candidate diff\n")
			if len(v) != 1 || len(v[0].Checks) != 1 || v[0].Checks[0].Command != command || !ok || !strings.Contains(patch, "a/result") || strings.Contains(patch, "a/local-file") || strings.Contains(patch, "a/remote-file") {
				t.Fatalf("gate checks or comparison tree: %+v\n%s", v, patch)
			}
		})
	}
}

func TestLandingRechecksAfterBaseMovesAtReview(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	p.turns = []codex.Response{reply(write("result", "ready"), report("done", "ready"))}
	var latest string
	o.Reviewer = model(func(context.Context, codex.Request) (codex.Response, error) {
		if latest == "" {
			put(t, filepath.Join(g.Repo, "independent"), "local change")
			git(t, g.Repo, "add", "independent")
			setChecks(t, g.Repo, "git hash-object missing-after-advance")
			latest = git(t, g.Repo, "rev-parse", "HEAD")
		}
		return reply(reviewPass()), nil
	})
	res := runPassed(t, g, o)
	verdicts := gateResults(t)
	if res.Round != 2 || len(verdicts) != 2 || !verdicts[0].Pass || !verdicts[1].Pass || len(verdicts[0].BaseFailures.Keys) != 0 || !slices.Equal(verdicts[1].UnusableChecks, []string{"git hash-object missing-after-advance"}) || git(t, g.Repo, "rev-parse", res.Commit+"^") != latest || get(t, g.Repo, "independent") != "local change" {
		t.Fatalf("stale gate result accepted: %+v, %d verdicts", res, len(verdicts))
	}
}

type changingBaseWorker struct {
	taskloop.Worker
	started chan struct{}
}

func (w changingBaseWorker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	if c.Line != "wait-for-base-change" {
		return w.Worker.Run(ctx, c)
	}
	close(w.started)
	<-ctx.Done()
	return sandbox.Result{Stopped: "canceled", Exit: -1}, nil
}

func TestLandingCatchUpConflictReturnsToCoordinator(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, "overlap.txt"), "old")
	git(t, g.Repo, "add", "overlap.txt")
	setChecks(t, g.Repo, "wait-for-base-change")
	started := make(chan struct{})
	start := o.StartWorker
	o.StartWorker = func(ctx context.Context, exe, dir string, p sandbox.Policy, e sandbox.Env) (taskloop.Worker, error) {
		w, err := start(ctx, exe, dir, p, e)
		return changingBaseWorker{w, started}, err
	}
	p.turns = []codex.Response{
		reply(write("overlap.txt", "implementer edit"), report("done", "ready")),
		reply(call("read", "path", "overlap.txt")),
		reply(write("overlap.txt", "both edits"), report("done", "resolved")),
	}
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	turn := 0
	o.Orchestrator = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		turn++
		switch turn {
		case 1:
			return reply(spawn("edit base"), call("wait")), nil
		case 2:
			select {
			case <-started:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			case <-time.After(time.Minute):
				return codex.Response{}, fmt.Errorf("base check did not start")
			}
			put(t, filepath.Join(g.Repo, "overlap.txt"), "human edit")
			setChecks(t, g.Repo, "echo new-base")
			return reply(propose()), nil
		default:
			expectOutput(t, r, "propose_done", "base 병합 충돌", "overlap.txt")
			return pieceCycle(), nil
		}
	})
	res := runPassed(t, g, o)
	if turn != 3 || res.Round != 1 || len(gateResults(t)) != 1 || get(t, g.Repo, "overlap.txt") != "both edits" {
		t.Fatalf("conflict ended round: %+v, turns %d", res, turn)
	}
	detail, err := o.Store.ConsoleDetail(t.Context(), g.ID)
	if err != nil || strings.Contains(string(detail.Baseline), "wait-for-base-change") || slices.ContainsFunc(detail.Decisions, func(d json.RawMessage) bool { return strings.Contains(string(d), "cmd:wait-for-base-change") }) {
		t.Fatalf("canceled baseline reported as failure: %s, %v", detail.Baseline, err)
	}
	if text := messages(p.requests[2]); !strings.Contains(text, "<<<<<<<") || !strings.Contains(text, "human edit") || !strings.Contains(text, "implementer edit") {
		t.Fatal("implementer did not receive both changes and conflict markers", text)
	}
}

func TestLandingWorktreeConflict(t *testing.T) {
	t.Parallel()
	for _, resolved := range []bool{true, false} {
		name := "unresolved"
		if resolved {
			name = "resolved"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, o, p := fixture(t, testdir.New(t))
			origin := fakeOrigin(t, g)
			base := git(t, g.Repo, "rev-parse", "HEAD")
			put(t, filepath.Join(g.Repo, "base"), "human edit")
			p.turns = []codex.Response{reply(write("base", "landed edit"), report("done", "ready"))}
			if resolved {
				p.turns = append(p.turns,
					reply(write("base", "first resolution"), report("done", "solved")),
					reply(call("read", "path", "base")),
					reply(write("base", "both edits"), report("done", "newer edit retained")))
				o.Implementer = model(func(ctx context.Context, req codex.Request) (codex.Response, error) {
					if len(p.requests) == 1 {
						// The user edits again after the first backup, while its conflict is being resolved.
						put(t, filepath.Join(g.Repo, "base"), "newer human edit")
					}
					return p.Complete(ctx, req)
				})
			} else {
				p.turns = append(p.turns, reply(report("blocked", "cannot resolve")), reply(report("blocked", "still blocked")))
			}
			o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
			res := runPassed(t, g, o)
			checkLandingRecord(t, g, res)
			if res.Backup == "" || git(t, origin, "rev-parse", g.Base) != res.Commit || git(t, origin, "show", g.Base+":base") != "landed edit" {
				t.Fatalf("missing remote landing or backup %+v", res)
			}
			if len(p.requests) < 2 || !strings.Contains(messages(p.requests[1]), "base") || p.requests[1].RunID == p.requests[0].RunID {
				t.Fatalf("missing fresh conflict-resolution session (%d calls): %+v", len(p.requests), res)
			}
			wantHead, wantFile := base, "human edit"
			if resolved {
				wantHead, wantFile = res.Commit, "both edits"
				if len(p.requests) != 4 || !strings.Contains(messages(p.requests[3]), "newer human edit") {
					t.Fatal("expected a new backup and resolution of the later edit")
				}
			} else if len(p.requests) != 3 || p.requests[1].RunID == p.requests[2].RunID {
				t.Fatal("expected one fresh retry without a fallback model")
			}
			if git(t, g.Repo, "rev-parse", "HEAD") != wantHead || get(t, g.Repo, "base") != wantFile {
				t.Fatal("wrong local state after conflict", res)
			}
		})
	}
}

func checkBackupFiles(t *testing.T, res taskloop.Result, staged string) {
	t.Helper()
	internal := filepath.Join(filepath.Dir(filepath.Dir(res.Dir)), "internal.git")
	if git(t, internal, "show", res.Backup+":base") != "worktree version" || git(t, internal, "show", res.Backup+":local.tmp") != "ignored" || git(t, internal, "show", res.Backup+":notes") != "untracked" {
		t.Fatal("incomplete worktree backup")
	}
	if !strings.Contains(git(t, internal, "rev-list", "--objects", res.Backup), staged) || git(t, internal, "ls-tree", res.Backup, "--", "ignored-folder") != "" {
		t.Fatal("backup must retain the index and omit ignored folders")
	}
	if git(t, internal, "show", res.Backup+":settings/local.tmp") != "nested ignored file" {
		t.Fatal("ignored file in a regular directory missing from backup")
	}
}

func TestResumeConflictingGateDefinitions(t *testing.T) {
	t.Parallel()
	root := testdir.New(t)
	g, o, p := fixture(t, root)
	origin := fakeOrigin(t, g)
	peer := filepath.Join(root, "peer")
	git(t, root, "clone", "--local", origin, peer)
	for _, dir := range []string{peer, g.Repo} {
		put(t, filepath.Join(dir, gate.Filename), `{"checks":[{"run":"echo `+filepath.Base(dir)+`"}]}`)
		git(t, dir, "commit", "-am", "change gate")
	}
	git(t, peer, "push", "origin", g.Base)
	p.turns = []codex.Response{reply(write("result", "ok"), report("done", "ready"))}
	first := &script{turns: []codex.Response{pieceCycle()}}
	o.Orchestrator = first
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("expected interrupted coordinator")
	}
	expectOutput(t, first.requests[len(first.requests)-1], "propose_done", "base 병합 충돌", gate.Filename)
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	o.Implementer = &script{turns: []codex.Response{reply(write(gate.Filename, `{"checks":[{"run":"echo resolved"}]}`), report("done", "resolved"))}}
	o.Reviewer = &script{turns: []codex.Response{reply(reviewPass())}}
	runPassed(t, g, o)
	verdicts := gateResults(t)
	if len(verdicts) != 1 || len(verdicts[0].Checks) != 1 || verdicts[0].Checks[0].Command != "echo resolved" {
		t.Fatalf("resolved gate did not run: %+v", verdicts)
	}
}

func putExecutable(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(contents), 0700); err != nil {
		t.Fatal(err)
	}
}
