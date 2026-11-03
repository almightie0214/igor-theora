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
	"testing/synctest"
)

func TestTaskGitState(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"head", "detached", "branch", "merge"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) {

			checkTaskGitChange(t, kind, false)
		}))
	}
	t.Run("lane_join", fixtureBubble(func(t *testing.T) { checkTaskGitChange(t, "head", true) }))
	t.Run("record_failure", checkTaskGitRecordFailure)
	for _, kind := range []string{"read", "head"} {
		t.Run("retry_after_changed_"+kind, fixtureBubble(func(t *testing.T) { checkTaskGitRejectedAgain(t, kind) }))
	}
	for _, after := range []bool{false, true} {
		name := "read_before_model"
		if after {
			name = "read_after_model"
		}
		t.Run(name, fixtureBubble(func(t *testing.T) { checkTaskGitReadFailure(t, after) }))
	}
	t.Run("capture_sync_changed", checkTaskCaptureSyncChanged)
	t.Run("engine_conflict", checkTaskGitConflict)
	t.Run("next_attempt", checkTaskGitNextAttempt)
	t.Run("sequencer", fixtureBubble(func(t *testing.T) { checkTaskSequencer(t, false) }))
	t.Run("file_edit", fixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		f.done()
		if got := f.fileAt(f.remoteHead(), "t1.txt"); got != "implemented\n" {
			t.Fatal(got)
		}
	}))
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
	prepareAttemptChoices(t, f)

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
	f.until(func() bool {
		for _, run := range f.runs("t1") {
			if run.ParentRun == 0 && run.Failure == graph.InternalError {
				return true
			}
		}
		return false
	})
	for _, job := range f.e.active {
		job.cancel()
	}
	f.waitJobs()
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
	prepareAttemptChoices(t, f)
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
				return codex.Response{}, codex.ErrProviderUnavailable
			}
		}
		return response(laneTerminal("submit")), nil
	})
	f.until(func() bool {
		for _, run := range f.runs("t1") {
			if run.ParentRun == 0 && run.Failure == graph.InternalError {
				return true
			}
		}
		return false
	})
	for _, job := range f.e.active {
		job.cancel()
	}
	f.waitJobs()
	if f.provider.count("t1/implementer") < 2 {
		t.Fatal(f.task("t1"))
	}
	assertTaskGitUntouched(t, f, path, branch, original, kind)
	if len(f.calls("RemoveWorktree")) != 0 {
		t.Fatal("changed tree removed")
	}
}

func checkTaskGitRecordFailure(t *testing.T) { synctest.Test(t, bubblecheckTaskGitRecordFailure) }

func bubblecheckTaskGitRecordFailure(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)

	scopeSQL(t, f, `CREATE TRIGGER deny_task_git_note BEFORE INSERT ON events WHEN NEW.kind='note' AND NEW.payload LIKE '%task_git_state%' BEGIN SELECT RAISE(FAIL,'task state denied'); END`)
	f.until(func() bool {
		for _, run := range f.runs("t1") {
			if run.ParentRun == 0 && run.Failure == graph.InternalError {
				return true
			}
		}
		return false
	})
	for _, job := range f.e.active {
		job.cancel()
	}
	f.waitJobs()
	if f.provider.count("t1/implementer") != 0 {
		t.Fatal(f.task("t1"), f.provider.count("t1/implementer"))
	}
	if len(f.calls("Capture")) != 0 || len(f.calls("PushCommit")) != 0 {
		t.Fatal("record failure created candidate or published")
	}
}

func checkTaskCaptureSyncChanged(t *testing.T) { synctest.Test(t, bubblecheckTaskCaptureSyncChanged) }

func bubblecheckTaskCaptureSyncChanged(t *testing.T) {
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
	restarted, err := f.e.resume(f.ctx, a.task)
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

func checkTaskGitConflict(t *testing.T) { synctest.Test(t, bubblecheckTaskGitConflict) }

func bubblecheckTaskGitConflict(t *testing.T) {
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
			return codex.Response{}, fmt.Errorf("conflict state missing: %w", err)
		}
		if err := os.WriteFile(filepath.Join(path, "base.txt"), []byte("resolved\n"), 0600); err != nil {
			t.Error(err)
			return codex.Response{}, err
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
	prepareAttemptChoices(t, f)

	g := &taskStateFailureGit{Git: f.git}
	g.fail.Store(!after)
	f.e.deps.Git = g
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		g.fail.Store(true)
		return codex.Response{}, fmt.Errorf("end implementation after state read failure")
	})
	f.until(func() bool {
		for _, run := range f.runs("t1") {
			if run.ParentRun == 0 && run.Failure == graph.InternalError {
				return true
			}
		}
		return false
	})
	for _, job := range f.e.active {
		job.cancel()
	}
	f.waitJobs()
	want := 0
	if after {
		want = 1
	}
	if f.provider.count("t1/implementer") != want {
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
		t.Run(name, fixtureBubble(func(t *testing.T) { checkCaptureRestart(t, valid) }))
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
	restarted, err := f.e.resume(f.ctx, a.task)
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
	restarted, err := f.e.resume(f.ctx, a.task)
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

func checkTaskGitNextAttempt(t *testing.T) { synctest.Test(t, bubblecheckTaskGitNextAttempt) }

func bubblecheckTaskGitNextAttempt(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)

	path, _ := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			changeTaskGit(t, f, path, "head")
			return codex.Response{}, fmt.Errorf("end implementation after head change")
		}
		if n > 2 {
			t.Error(laneRequestText(req))
			return codex.Response{}, fmt.Errorf("unexpected further implementation request")
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked || f.task("t1").Status == graph.Done })
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 2 {
		t.Fatal(task, f.log.String())
	}
	if f.fileAt(f.remoteHead(), "t1.txt") != "fresh\n" {
		t.Fatal("changed tree was reused or modified")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("previous attempt tree survived the new attempt", err)
	}
	if len(f.calls("Carry")) != 0 {
		t.Fatal("changed tree carried", f.calls("Carry"))
	}
}
