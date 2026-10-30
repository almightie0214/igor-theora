package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTaskGitState(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"head", "detached", "branch", "merge"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			checkTaskGitChange(t, kind, false)
		})
	}
	t.Run("lane_join", func(t *testing.T) { checkTaskGitChange(t, "head", true) })
	t.Run("record_failure", checkTaskGitRecordFailure)
	for _, kind := range []string{"read", "head"} {
		t.Run("retry_after_changed_"+kind, func(t *testing.T) { checkTaskGitRejectedAgain(t, kind) })
	}
	for _, after := range []bool{false, true} {
		name := "read_before_model"
		if after {
			name = "read_after_model"
		}
		t.Run(name, func(t *testing.T) { checkTaskGitReadFailure(t, after) })
	}
	t.Run("capture_restart", checkTaskGitCaptureRestart)
	t.Run("capture_sync_changed", checkTaskCaptureSyncChanged)
	t.Run("capture_sync_mark_restart", checkMarkedCaptureSyncRestart)
	t.Run("capture_restart_chain", checkTaskCaptureRestartChain)
	t.Run("head_sync_restart", checkTaskHeadSyncRestart)
	t.Run("head_sync_two_restart", checkTwoHeadSyncRestart)
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("head_sync_row_restart_%t", changed), func(t *testing.T) { checkHeadSyncRowRestart(t, changed) })
	}
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("head_sync_note_restart_%t", changed), func(t *testing.T) { checkTaskHeadSyncNoteRestart(t, changed) })
	}
	for _, valid := range []bool{true, false} {
		t.Run(fmt.Sprintf("head_sync_conflict_%t", valid), func(t *testing.T) { checkHeadSyncConflictRestart(t, valid) })
		t.Run(fmt.Sprintf("move_sync_conflict_%t", valid), func(t *testing.T) { checkMoveSyncConflictRestart(t, valid) })
	}
	t.Run("engine_conflict", checkTaskGitConflict)
	for _, attempt := range []int{1, 2} {
		t.Run(fmt.Sprintf("head_sync_failed_inherit_%d", attempt), func(t *testing.T) { checkFailedHeadSyncInherit(t, attempt) })
	}
	for _, phase := range []string{"before", "after", "changed"} {
		t.Run("failure_abort_restart_"+phase, func(t *testing.T) { checkFailureAbortRestart(t, phase) })
	}
	for _, kind := range []string{"markers", "sync"} {
		for _, phase := range []string{"finished", "before", "after", "changed", "repeat", "repeat_changed", "repeat_head", "prepare_empty", "prepare_clean", "prepare_next", "prepare_clean_next"} {
			t.Run("capture_abort_"+kind+"_"+phase, func(t *testing.T) { checkCaptureAbort(t, kind, phase, false) })
		}
		for _, phase := range []string{"before", "after", "repeat"} {
			t.Run("capture_abort_run_"+kind+"_"+phase, func(t *testing.T) { checkCaptureAbort(t, kind, phase, true) })
		}
	}
	t.Run("head_sync_prior_abort_inherit", checkHeadSyncPriorAbortInherit)
	t.Run("interrupted", checkTaskGitInterrupted)
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprintf("sequencer_interrupted_%t", interrupted), func(t *testing.T) { checkTaskSequencer(t, interrupted) })
	}
	t.Run("next_attempt", checkTaskGitNextAttempt)
	for _, owner := range []bool{true, false} {
		t.Run(fmt.Sprintf("missing_tree_owner_%t", owner), func(t *testing.T) { checkTaskMissingTree(t, owner) })
	}
	t.Run("file_edit", func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.done()
		if got := f.fileAt(f.remoteHead(), "t1.txt"); got != "implemented\n" {
			t.Fatal(got)
		}
	})
}

func interruptedAbortPrepare(t *testing.T, f *fixture, a *attemptState, phase string) {
	next := f.e.newAttempt(a.task, nil)
	designOK(t, f.e.openStage(f.ctx, next, "prepare"))
	if strings.Contains(phase, "clean") {
		runs := f.runs("t1")
		source, err := f.e.inheritSource(f.ctx, next, f.git, runs)
		if err != nil || source == nil {
			t.Fatal("abort source missing", err)
		}
		designOK(t, f.e.cleanAdoptSource(f.ctx, next, f.git, source, runs))
		designOK(t, f.e.writeNote(f.ctx, next.runID, map[string]string{"inspection": "complete"}))
	}
	designOK(t, f.e.closeStage(f.ctx, next, context.Canceled, ""))
	if strings.HasSuffix(phase, "next") {
		a.task.Attempt++
	}
}

func changeTaskGit(t *testing.T, f *fixture, path, kind string) string {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	w := g.state.worktrees[path]
	switch kind {
	case "head":
		id := g.state.commit([]string{w.head}, g.state.commits[w.head].files, "outside commit")
		g.state.setHead(path, id)
		w = g.state.worktrees[path]
	case "detached":
		w.branch = ""
	case "branch":
		w.branch = "other"
		g.state.branches[w.branch] = w.head
	case "merge":
		w.pending, w.target = true, w.head
	}
	g.state.worktrees[path] = w
	if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("local work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return w.head
}

func checkTaskGitChange(t *testing.T, kind string, lane bool) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	path, branch := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
	var changed string
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.branches["other-task"] = f.base
	otherHead := g.state.commit([]string{f.base}, g.state.commits[f.base].files, "other task")
	g.state.mu.Unlock()
	parentStep := 0
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if laneRequestIndex(req) > 0 {
			changed = changeTaskGit(t, f, path, kind)
			g.state.mu.Lock()
			g.state.branches["other-task"] = otherHead
			g.state.mu.Unlock()
			return response(laneTerminal("submit")), nil
		}
		if lane {
			parentStep++
			if parentStep == 1 {
				return response(toolCall("delegate", map[string]any{"lanes": laneInputs()[:1]})), nil
			}
			return response(laneTerminal("submit")), nil
		}
		changed = changeTaskGit(t, f, path, kind)
		g.state.mu.Lock()
		g.state.branches["other-task"] = otherHead
		g.state.mu.Unlock()
		return response(laneTerminal("submit")), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	if f.task("t1").BlockedReason != "internal_error" {
		t.Fatal(f.task("t1"))
	}
	assertTaskGitUntouched(t, f, path, branch, changed, kind)
	if got := f.branchHead("other-task"); got != otherHead {
		t.Fatalf("other task ref changed: %s != %s", got, otherHead)
	}
}

func assertTaskGitUntouched(t *testing.T, f *fixture, path, branch, changed, kind string) {
	if len(f.calls("SubmitTree")) != 0 || len(f.calls("Capture")) != 0 || len(f.calls("PushCommit")) != 0 || len(f.calls("Salvage")) != 0 {
		t.Fatalf("changed tree used: submit=%v capture=%v push=%v salvage=%v", f.calls("SubmitTree"), f.calls("Capture"), f.calls("PushCommit"), f.calls("Salvage"))
	}
	if got := f.treeHead(path); got != changed {
		t.Fatalf("head changed: %s != %s", got, changed)
	}
	data, err := os.ReadFile(filepath.Join(path, "t1.txt"))
	if err != nil || string(data) != "local work\n" {
		t.Fatalf("worktree: %q %v", data, err)
	}
	if f.branchHead(branch) != changed && kind == "head" {
		t.Fatal("task ref changed")
	}
	if f.remoteHead() != f.base {
		t.Fatal("remote changed")
	}
	assertTaskGitChangedNote(t, f)
}

func assertTaskGitChangedNote(t *testing.T, f *fixture) {
	found := false
	for _, run := range f.runs("t1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			found = found || strings.Contains(event.Payload, "task_git_changed")
		}
	}
	if !found {
		t.Fatal("changed tree not recorded")
	}
}

func checkTaskGitRejectedAgain(t *testing.T, kind string) {
	f := newFixture(t, oneTask(), nil)
	// Keep unrelated background worktree cleanup outside the task-state observation.
	f.provider.set("t1/maestro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.e.deps.Limits.MaxAttempts = 1
	path, branch := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
	fault := &taskStateFailureGit{Git: f.git}
	f.e.deps.Git = fault
	var original string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			original = f.treeHead(path)
			if kind == "read" {
				fault.fail.Store(true)
				if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("local work\n"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				changeTaskGit(t, f, path, "head")
			}
		} else {
			fault.fail.Store(false)
			if kind == "head" {
				g := f.git.(*fakeGit)
				g.state.mu.Lock()
				g.state.setHead(path, original)
				g.state.mu.Unlock()
			}
			if n > 1 {
				return response(toolCall("ask_user", map[string]any{"question": "Why was submit rejected?"})), nil
			}
		}
		return response(laneTerminal("submit")), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	if f.task("t1").BlockedReason != "internal_error" || f.provider.count("t1/implementer") < 2 {
		t.Fatal(f.task("t1"))
	}
	assertTaskGitUntouched(t, f, path, branch, original, kind)
	if len(f.calls("RemoveWorktree")) != 0 {
		t.Fatal("changed tree removed")
	}
}

func checkTaskGitRecordFailure(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	scopeSQL(t, f, `CREATE TRIGGER deny_task_git_note BEFORE INSERT ON events WHEN NEW.kind='note' AND NEW.payload LIKE '%task_git_state%' BEGIN SELECT RAISE(FAIL,'task state denied'); END`)
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	if f.task("t1").BlockedReason != "internal_error" || f.provider.count("t1/implementer") != 0 {
		t.Fatal(f.task("t1"), f.provider.count("t1/implementer"))
	}
	if len(f.calls("Capture")) != 0 || len(f.calls("PushCommit")) != 0 {
		t.Fatal("record failure created candidate or published")
	}
}

func checkTaskCaptureRestartChain(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.recordCaptureIntent(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	commit, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "capture", Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	checkCaptureRestartResult(t, f, a, commit, true)
}

func markedCaptureFixture(t *testing.T) (*fixture, *attemptState, *taskStateFailureGit, string) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	target := moveSyncHead(f, "upstream.txt", "new\n")
	fault := &taskStateFailureGit{Git: f.git}
	fault.fail.Store(true)
	f.e.deps.Git = fault
	if err := f.e.finishCaptureSync(f.ctx, a, captureSyncNote{From: a.base, To: target, Candidate: a.candidate}); err == nil || !a.gitChanged {
		t.Fatal("failed read did not mark capture sync", err)
	}
	return f, a, fault, target
}

func checkMarkedCaptureSyncRestart(t *testing.T) {
	f, a, fault, target := markedCaptureFixture(t)
	head, branch := f.treeHead(a.worktree), f.branchHead(a.branch)
	file, err := os.ReadFile(filepath.Join(a.worktree, "t1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	captures, merges, pushes, removals := len(f.calls("Capture")), len(f.calls("MergeHead")), len(f.calls("PushCommit")), len(f.calls("RemoveWorktree"))
	a.result = nil
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	fault.fail.Store(false)
	f.e = New(f.e.deps)
	if next, err := f.e.restartAttempt(f.ctx, a.task); err == nil {
		t.Fatal("marked capture accepted", next)
	}
	fresh := f.e.newAttempt(a.task, nil)
	fresh.captureSync = &captureSyncNote{From: a.base, To: target, Candidate: a.candidate}
	if err := f.e.openStage(f.ctx, fresh, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.capture(f.ctx, fresh); err == nil || !fresh.gitChanged {
		t.Fatal("marked capture sync reused", err)
	}
	after, err := os.ReadFile(filepath.Join(a.worktree, "t1.txt"))
	if err != nil || string(after) != string(file) || f.treeHead(a.worktree) != head || f.branchHead(a.branch) != branch {
		t.Fatal("marked capture state changed", err)
	}
	if len(f.calls("Capture")) != captures || len(f.calls("MergeHead")) != merges || len(f.calls("PushCommit")) != pushes || len(f.calls("RemoveWorktree")) != removals {
		t.Fatal("marked capture used")
	}
}

func checkTaskCaptureSyncChanged(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	note := captureSyncNote{From: a.base, To: f.commit(map[string]string{"other.txt": "upstream"}), Candidate: a.candidate}
	changed := changeTaskGit(t, f, a.worktree, "head")
	before := len(f.calls("Capture"))
	if err := f.e.finishCaptureSync(f.ctx, a, note); err == nil || !a.gitChanged {
		t.Fatal("unexpected sync HEAD accepted", err)
	}
	if f.treeHead(a.worktree) != changed || len(f.calls("Capture")) != before || len(f.calls("PushCommit")) != 0 {
		t.Fatal("changed sync tree used")
	}
	data, err := os.ReadFile(filepath.Join(a.worktree, "t1.txt"))
	if err != nil || string(data) != "local work\n" {
		t.Fatal("changed sync file lost", string(data), err)
	}
	assertTaskGitChangedNote(t, f)
}

func checkTaskHeadSyncRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	target := moveSyncHead(f, "upstream.txt", "upstream\n")
	if err := f.e.recordHeadIntent(f.ctx, a, target); err != nil {
		t.Fatal(err)
	}
	repo, err := f.e.repo(f.ctx, a.branch)
	if err != nil {
		t.Fatal(err)
	}
	if files, err := repo.MergeHead(f.ctx, a.worktree, target); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	merged := f.treeHead(a.worktree)
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || restarted == nil || restarted.base != target || restarted.gitExpected == nil || restarted.gitExpected.Head != merged {
		t.Fatal("head sync intent not restored", restarted, err)
	}
}

func headSyncStart(t *testing.T) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	return f, a
}

func assertHeadMerged(t *testing.T, f *fixture, id int64) {
	if note := readHeadSync(syncEvents(t, f, id)); note == nil || note.Outcome != "merged" {
		t.Fatal("sync note missing", note)
	}
}

func checkTwoHeadSyncRestart(t *testing.T) {
	f, a := headSyncStart(t)
	moveSyncHead(f, "first.txt", "first\n")
	a.syncHead = true
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	first, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || first == nil {
		t.Fatal("first sync restart", err)
	}
	target := moveSyncHead(f, "second.txt", "second\n")
	if err := f.e.openStage(f.ctx, first, "implement"); err != nil {
		t.Fatal(err)
	}
	merged := f.treeHead(first.worktree)
	assertHeadMerged(t, f, first.runID)
	if err := f.e.closeStage(f.ctx, first, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || next == nil || next.base != target || next.gitExpected == nil || next.gitExpected.Head != merged {
		t.Fatal("two syncs not restored", next, err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("two syncs marked changed", bad, err)
	}
}

func checkHeadSyncRowRestart(t *testing.T, changed bool) {
	f, a := headSyncStart(t)
	target := moveSyncHead(f, "upstream.txt", "upstream\n")
	a.syncHead = true
	if err := f.e.prepareOpeningSync(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	merged := f.treeHead(a.worktree)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID, Attempt: a.task.Attempt, Round: a.round, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	a.runID, a.stage, a.result = id, "implement", nil
	if changed {
		merged = changeTaskGit(t, f, a.worktree, "head")
	}
	pushes, captures := len(f.calls("PushCommit")), len(f.calls("Capture"))
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if changed {
		checkHeadSyncRejected(t, f, a, restarted, merged, pushes, captures, err)
		return
	}
	if err != nil || restarted == nil || restarted.base != target || restarted.gitExpected == nil || restarted.gitExpected.Head != merged {
		t.Fatal("unrecorded sync not restored", restarted, err)
	}
	checkRepeatedSync(t, f, a, restarted, merged)
}

func checkRepeatedSync(t *testing.T, f *fixture, a, restarted *attemptState, merged string) {
	if err := f.e.openStage(f.ctx, restarted, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, restarted, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || next == nil || next.gitExpected == nil || next.gitExpected.Head != merged {
		t.Fatal("repeated head sync restart", next, err)
	}
	checkHeadSyncDirection(t, f, next)
	if err := f.e.closeStage(f.ctx, next, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	if again, err := f.e.restartAttempt(f.ctx, a.task); err != nil || again == nil {
		t.Fatal("edited sync restart", again, err)
	}
}

func checkHeadSyncDirection(t *testing.T, f *fixture, restarted *attemptState) {
	if !strings.Contains(restarted.feedback, "엔진이 그 head를 이 worktree에 병합했다") {
		t.Fatal("sync direction missing", restarted.feedback)
	}
	seen := false
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		for _, item := range req.Items {
			if strings.Contains(item.Text, "엔진이 그 head를 이 worktree에 병합했다") {
				seen = true
			}
		}
		return writeSubmit("t1.txt", "resumed\n"), nil
	})
	if err := f.e.openStage(f.ctx, restarted, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.implement(f.ctx, restarted); err != nil || !seen {
		t.Fatal("sync direction not delivered", err)
	}
}

func checkTaskHeadSyncNoteRestart(t *testing.T, changed bool) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	target := moveSyncHead(f, "upstream.txt", "upstream\n")
	a.syncHead = true
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	merged := f.treeHead(a.worktree)
	assertHeadMerged(t, f, a.runID)
	if changed {
		merged = changeTaskGit(t, f, a.worktree, "head")
	}
	pushes, captures := len(f.calls("PushCommit")), len(f.calls("Capture"))
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if changed {
		checkHeadSyncRejected(t, f, a, restarted, merged, pushes, captures, err)
		return
	}
	checkHeadSyncRestored(t, f, a, restarted, target, merged, err)
}

func checkHeadSyncRestored(t *testing.T, f *fixture, a, restarted *attemptState, target, merged string, err error) {
	if err != nil || restarted == nil || restarted.base != target || restarted.gitExpected == nil || restarted.gitExpected.Head != merged {
		t.Fatal("recorded sync not restored", restarted, err)
	}
	if restarted.headNote != nil {
		t.Fatal("already recorded sync would be written twice", restarted.headNote)
	}
	if err := f.e.openStage(f.ctx, restarted, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, restarted, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next, err := f.e.restartAttempt(f.ctx, a.task)
	if err != nil || next == nil || next.gitExpected == nil || next.gitExpected.Head != merged {
		t.Fatal("second restart did not retain sync", next, err)
	}
	checkHeadSyncDirection(t, f, next)
}

func checkHeadSyncRejected(t *testing.T, f *fixture, a, restarted *attemptState, head string, pushes, captures int, err error) {
	if err == nil {
		t.Fatal("unexpected commit accepted", restarted)
	}
	if f.treeHead(a.worktree) != head || f.branchHead(a.branch) != head || len(f.calls("Capture")) != captures || len(f.calls("PushCommit")) != pushes {
		t.Fatalf("unexpected tree changed or used: head=%s branch=%s want=%s capture=%v push=%d/%d", f.treeHead(a.worktree), f.branchHead(a.branch), head, f.calls("Capture"), len(f.calls("PushCommit")), pushes)
	}
	data, readErr := os.ReadFile(filepath.Join(a.worktree, "t1.txt"))
	if readErr != nil || string(data) != "local work\n" {
		t.Fatal("unexpected tree file changed", readErr)
	}
	assertTaskGitChangedNote(t, f)
}

func checkHeadSyncConflictRestart(t *testing.T, valid bool) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	file := filepath.Join(a.worktree, "base.txt")
	if err := os.WriteFile(file, []byte("candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "candidate", Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	target := moveSyncHead(f, "base.txt", "upstream\n")
	if err := f.e.recordHeadIntent(f.ctx, a, target); err != nil {
		t.Fatal(err)
	}
	if !valid {
		target = moveSyncHead(f, "base.txt", "other\n")
	}
	before := makeSyncConflict(t, f, a.worktree, file, target)
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if !valid {
		if err == nil {
			t.Fatal("wrong target accepted", restarted)
		}
		checkRejectedSync(t, f, a.worktree, file, before, candidate)
		assertTaskGitChangedNote(t, f)
		return
	}
	if err != nil || restarted == nil {
		t.Fatal("conflict not restored", restarted, err)
	}
	checkRestoredSync(t, f, restarted, file, candidate)
}

func checkRestoredSync(t *testing.T, f *fixture, a *attemptState, file, candidate string) {
	if f.git.PendingMerge(f.ctx, a.worktree) || f.treeHead(a.worktree) != candidate || a.headNote == nil || a.headNote.Outcome != "conflict" {
		t.Fatal("conflict state or notice", a.headNote)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != "candidate\n" {
		t.Fatal("candidate file lost", string(after), err)
	}
}

func checkMoveSyncConflictRestart(t *testing.T, valid bool) {
	f, source, a, note := moveFixture(t)
	advanceMoveFixture(t, f, source, a, "after_owner")
	target := moveSyncHead(f, "kept.txt", "upstream\n")
	head := f.treeHead(a.worktree)
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"inherit_sync_intent": map[string]any{"journal_run": note.JournalRun, "head": head, "target": target, "clean": true}}); err != nil {
		t.Fatal(err)
	}
	if !valid {
		target = moveSyncHead(f, "kept.txt", "other\n")
	}
	file := filepath.Join(a.worktree, "kept.txt")
	before := makeSyncConflict(t, f, a.worktree, file, target)
	carry := len(f.calls("Carry"))
	ok, err := f.e.completeMove(f.ctx, a, f.git, f.runs("t1"), note)
	if !valid {
		if err == nil || ok {
			t.Fatal("wrong move target accepted", err)
		}
		checkRejectedSync(t, f, a.worktree, file, before, head)
		if len(f.calls("Carry")) != carry || len(f.calls("RemoveRegistered")) != 0 {
			t.Fatal("wrong move target carried or removed")
		}
		return
	}
	if err != nil || !ok || f.git.PendingMerge(f.ctx, a.worktree) || f.treeHead(a.worktree) != head || len(f.calls("Carry")) != carry {
		t.Fatal("move conflict not restored", ok, err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != "kept" {
		t.Fatal("carried file lost", string(after), err)
	}
}

func makeSyncConflict(t *testing.T, f *fixture, path, file, target string) []byte {
	if files, err := f.git.MergeHead(f.ctx, path, target); err != nil || len(files) == 0 {
		t.Fatal("expected conflict", files, err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return before
}

func checkRejectedSync(t *testing.T, f *fixture, path, file string, before []byte, head string) {
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(before) || !f.git.PendingMerge(f.ctx, path) || f.treeHead(path) != head {
		t.Fatal("rejected conflict state changed", err)
	}
	if len(f.calls("AbortMerge")) != 0 || len(f.calls("PushCommit")) != 0 {
		t.Fatal("rejected conflict aborted or published")
	}
}

func checkTaskGitConflict(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	path, branch := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
	var head string
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			head = moveSyncHead(f, "base.txt", "upstream\n")
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		before, err := f.git.TaskState(f.ctx, path, branch)
		if err != nil || len(before.Operations) != 1 || before.Operations[0] != "MERGE_HEAD="+head {
			t.Errorf("missing engine conflict state: %+v %v", before, err)
			return response(toolCall("ask_user", map[string]any{"question": "Conflict state missing"})), nil
		}
		if err := os.WriteFile(filepath.Join(path, "base.txt"), []byte("resolved\n"), 0600); err != nil {
			t.Error(err)
			return response(toolCall("ask_user", map[string]any{"question": "Conflict file unavailable"})), nil
		}
		after, err := f.git.TaskState(f.ctx, path, branch)
		if err != nil || after.Head != before.Head || len(after.Operations) != 1 || after.Operations[0] != before.Operations[0] {
			t.Errorf("editing changed conflict state: %+v %v", after, err)
		}
		return response(laneTerminal("submit")), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if f.task("t1").Status != graph.Done || f.fileAt(f.remoteHead(), "base.txt") != "resolved\n" {
		t.Fatalf("conflict did not finish: %+v %s", f.task("t1"), f.log.String())
	}
}

func checkTaskGitReadFailure(t *testing.T, after bool) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	g := &taskStateFailureGit{Git: f.git}
	g.fail.Store(!after)
	f.e.deps.Git = g
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		g.fail.Store(true)
		return response(toolCall("ask_user", map[string]any{"question": "Continue?"})), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	want := 0
	if after {
		want = 1
	}
	if f.task("t1").BlockedReason != "internal_error" || f.provider.count("t1/implementer") != want {
		t.Fatal(f.task("t1"), f.provider.count("t1/implementer"))
	}
	if len(f.calls("Capture")) != 0 || len(f.calls("PushCommit")) != 0 || len(f.calls("Salvage")) != 0 {
		t.Fatal("read error used an unverified tree")
	}
}

func checkTaskGitCaptureRestart(t *testing.T) {
	for _, valid := range []bool{true, false} {
		name := "engine_commit"
		if !valid {
			name = "unexpected_commit"
		}
		t.Run(name, func(t *testing.T) { checkCaptureRestart(t, valid) })
	}
}

func checkCaptureRestart(t *testing.T, valid bool) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.recordCaptureIntent(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if !valid {
		if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("unexpected\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "Capture task", Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	checkCaptureRestartResult(t, f, a, commit, valid)
}

func checkCaptureRestartResult(t *testing.T, f *fixture, a *attemptState, commit string, valid bool) {
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if !valid {
		if err == nil {
			t.Fatal("unexpected commit accepted", restarted)
		}
		if f.treeHead(a.worktree) != commit || f.remoteHead() != f.base || len(f.calls("PushCommit")) != 0 {
			t.Fatal("unexpected commit changed or published")
		}
		assertTaskGitChangedNote(t, f)
		return
	}
	if err != nil || restarted == nil {
		t.Fatal("engine commit not recognized", err)
	}
	out := f.e.runAttempt(f.ctx, restarted, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || f.fileAt(f.remoteHead(), "t1.txt") != "implemented\n" {
		t.Fatal("engine commit did not continue", out, f.log.String())
	}
	if len(f.calls("Capture")) != 1 {
		t.Fatal("restart captured twice", f.calls("Capture"))
	}
}

func checkTaskGitInterrupted(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	ctx, cancel := context.WithCancel(f.ctx)
	var changed string
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		changed = changeTaskGit(t, f, a.worktree, "head")
		cancel()
		return codex.Response{}, context.Canceled
	})
	err := f.e.implement(ctx, a)
	if failure(err) != graph.Interrupted {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	restarted, err := f.e.restartAttempt(f.ctx, a.task)
	if err == nil && restarted == nil {
		t.Fatal("restart discarded the recorded state")
	}
	if err == nil {
		out := f.e.runAttempt(f.ctx, restarted, false)
		if out.err != nil || out.event.Failure != graph.InternalError {
			t.Fatal(out)
		}
	}
	if f.provider.count("t1/implementer") != 1 || len(f.calls("SubmitTree")) != 0 || len(f.calls("Capture")) != 0 || len(f.calls("PushCommit")) != 0 {
		t.Fatal("restart used changed tree")
	}
	if got := f.treeHead(a.worktree); got != changed {
		t.Fatal("restart changed head", got, changed)
	}
	data, readErr := os.ReadFile(filepath.Join(a.worktree, "t1.txt"))
	if readErr != nil || string(data) != "local work\n" {
		t.Fatal("restart changed file", string(data), readErr)
	}
}

func checkTaskMissingTree(t *testing.T, owner bool) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	path, branch := f.e.taskTree(f.task("t1"), 1)
	head := f.branchHead(branch)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if !owner {
		if err := os.Remove(path + ".owner"); err != nil {
			t.Fatal(err)
		}
	}
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if f.task("t1").BlockedReason != "internal_error" || f.branchHead(branch) != head {
		t.Fatal("missing tree changed task ref", f.task("t1"))
	}
	if _, err := os.Stat(path + ".owner"); owner && err != nil {
		t.Fatal("missing tree owner removed", err)
	}
	assertTaskGitChangedNote(t, f)
}

func checkTaskGitNextAttempt(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	path, _ := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
	var changed string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			changed = changeTaskGit(t, f, path, "head")
			return response(toolCall("ask_user", map[string]any{"question": "Continue?"})), nil
		}
		if n > 2 {
			t.Log(laneRequestText(req))
			return response(toolCall("ask_user", map[string]any{"question": "Why was submit rejected?"})), nil
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 2 {
		t.Fatal(task, f.log.String())
	}
	if f.fileAt(f.remoteHead(), "t1.txt") != "fresh\n" || f.treeHead(path) != changed {
		t.Fatal("changed tree was reused or modified")
	}
	data, err := os.ReadFile(filepath.Join(path, "t1.txt"))
	if err != nil || string(data) != "local work\n" {
		t.Fatal("original tree lost", string(data), err)
	}
	if len(f.calls("Carry")) != 0 {
		t.Fatal("changed tree carried", f.calls("Carry"))
	}
}
