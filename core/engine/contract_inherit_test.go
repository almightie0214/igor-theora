package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseNextAttemptInheritsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
		}
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "kept\n"), nil
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2", "t1.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("inherited file = %q, %v", data, err)
		}
		requireText(t, req.Items[0].Text, "# Previous attempt", "Inherited worktree:", "Failure: gate_failed")
		if strings.Contains(req.Items[0].Text, "Salvage patch") || strings.Contains(req.Items[0].Text, "+kept") {
			t.Error("inherited packet included salvage body")
		}
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return !f.e.canStart() })
	if f.task("t1").Attempt != 2 {
		t.Fatalf("next attempt did not run: %+v", f.task("t1"))
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1")); !os.IsNotExist(err) {
		t.Fatalf("old attempt path remained after move: %v", err)
	}
	assertUnchangedHead(t, f)
	assertMoveJSON(t, f)
}

func caseInheritUnmergedNotice(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.GateFailed, graph.MergeRaced} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f, base := inheritNoticeFixture(t, kind)
			f.setGate(gateArgs("pass"))
			head := moveSyncHead(f, "base.txt", "upstream\n")
			seen := make(chan struct{}, 1)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 1 {
					text := req.Items[0].Text
					if kind == graph.MergeRaced {
						text = req.Items[len(req.Items)-1].Text
						requireText(t, text, "# Previous attempt", "Failure: merge_raced")
					} else {
						requireText(t, text, "Inherited worktree: yes", "base_commit: "+base)
						text = packetValue(text, "Inherited worktree: ")
					}
					checkUnmergedNotice(t, text, "conflict", base, head)
					seen <- struct{}{}
				}
				return writeSubmit("base.txt", "resolved\n"), nil
			})
			f.done()
			awaitSignal(t, f.waitCtx, seen)
			prepares := runsAt(f.runs("t1"), "prepare")
			if len(prepares) != 2 {
				t.Fatalf("prepare runs: %+v", prepares)
			}
			var result map[string]any
			if err := json.Unmarshal([]byte(prepares[1].Result), &result); err != nil || result["base_commit"] != base {
				t.Fatalf("unmerged prepare base changed: %s (%v)", prepares[1].Result, err)
			}
		})
	}
}

func inheritNoticeFixture(t *testing.T, kind graph.Failure) (*fixture, string) {
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	_, a := seedRestartAttempt(t, f)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "candidate\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	var cause error
	if kind == graph.GateFailed {
		a.entry = "gate"
		cause = f.e.rounds(f.ctx, a)
		if failure(cause) != graph.GateFailed {
			t.Fatalf("gate did not fail: %v", cause)
		}
	} else {
		if err := f.e.openStage(f.ctx, a, "merge"); err != nil {
			t.Fatal(err)
		}
		cause = &agent.RunError{Failure: string(graph.MergeRaced)}
	}
	out := f.e.fail(f.ctx, a, cause)
	if out.err != nil {
		t.Fatal(out.err)
	}
	if !out.choice {
		t.Fatal("failure did not continue", out)
	}
	return f, a.base
}

func assertMoveJSON(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "prepare") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != "note" || !strings.Contains(event.Payload, `"inherit_move"`) || strings.Contains(event.Payload, "inherit_move_done") {
				continue
			}
			var wrapped struct {
				Move map[string]any `json:"inherit_move"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &wrapped); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"from", "to", "from_branch", "to_branch", "commit", "journal_run"} {
				if _, ok := wrapped.Move[key]; !ok {
					t.Fatalf("persisted move note missing %s: %s", key, event.Payload)
				}
			}
			return
		}
	}
	t.Fatal("inherit_move note missing")
}

func assertUnchangedHead(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "capture") {
		if run.Attempt == 2 && strings.Contains(run.Result, `"unchanged":true`) && strings.Contains(run.Result, `"candidate_commit":"`) {
			return
		}
	}
	t.Fatal("unchanged inherited head was not the candidate")
}

func caseInheritRejectsMismatchedHead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)

	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(gateArgs("fail"))
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	cause := f.e.runAttemptStages(f.ctx, a, true)
	out := f.e.fail(f.ctx, a, cause)
	designOK(t, out.err)
	path, _ := f.e.taskTree(f.task("t1"), 1)
	original := f.base
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.setHead(path, f.base)
	err := fakeWriteTree(path, g.state.commits[f.base].files)
	g.state.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f.setGate(gateArgs("pass"))
	f.moveMain("HEAD")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("mismatched head was inherited")
		}
		if n > 3 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a = f.e.newAttempt(f.task("t1"), nil)
	cause = f.e.runAttemptStages(f.ctx, a, true)
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	if failure(cause) != graph.InternalError {
		t.Fatal(cause, f.log.String())
	}
	if f.treeHead(path) != original {
		t.Fatal("mismatched head was changed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("mismatched tree removed", err)
	}
	t.Run("InterruptedMoveOwnerMismatch", caseMoveOwnerMismatch)
	for _, phase := range []string{"before_carry", "after_carry", "after_rename", "after_move", "after_owner", "after_sync"} {
		t.Run(phase, func(t *testing.T) { checkMoveRestart(t, phase) })
	}
	for _, kind := range []string{"head", "operation", "file"} {
		t.Run("changed_"+kind, func(t *testing.T) { checkMoveChanged(t, kind) })
	}
	t.Run("conflict_failure_prepare", checkConflictFailurePrepare)
	for _, mode := range []string{"merged", "conflict", "during_complete", "dirty", "wrong_target", "wrong_parent"} {
		t.Run("move_two_sync_"+mode, func(t *testing.T) { checkMoveTwoSync(t, mode) })
	}
	inheritRestartCases(t)
}

func inheritRestartCases(t *testing.T) {
	for _, attempt := range []int{1, 2} {
		for _, phase := range []string{"before", "after", "changed"} {
			t.Run(fmt.Sprintf("source_abort_restart_%d_%s", attempt, phase), func(t *testing.T) { checkSourceAbortRestart(t, attempt, phase) })
		}
	}
	for _, abort := range []string{"after_abort", "source_abort"} {
		for _, sync := range []bool{false, true} {
			t.Run(fmt.Sprintf("prepare_%s_sync_%t", abort, sync), func(t *testing.T) { checkPrepareAfterAbort(t, abort, sync) })
		}
	}
	for _, valid := range []bool{true, false} {
		t.Run(fmt.Sprintf("prepare_sync_conflict_%t", valid), func(t *testing.T) { checkInPlaceSyncConflict(t, valid) })
	}
	for _, phase := range []string{"after_carry", "after_sync"} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("prepare_implement_%s_restart_%t", phase, again), func(t *testing.T) { checkPreparedImplement(t, phase, again) })
		}
	}
	for _, phase := range []string{"fresh", "before_carry", "after_carry", "after_sync"} {
		for _, valid := range []bool{true, false} {
			t.Run(fmt.Sprintf("prepare_%s_%t", phase, valid), func(t *testing.T) { checkPrepareRestart(t, phase, valid) })
		}
	}
}

func caseMoveOwnerMismatch(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	task, source := seedTaskImplementRun(t, f, "t1")
	if err := os.WriteFile(filepath.Join(source.worktree, "kept.txt"), []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	task.Attempt = 2
	a := f.e.newAttempt(task, nil)
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	note, err := f.e.startMove(f.ctx, a, treeSource{attempt: 1, path: source.worktree, branch: source.branch, commit: source.base, base: source.base})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source.worktree+".owner", []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	beforeCarry, beforePush := len(f.calls("Carry")), len(f.calls("PushCommit"))
	_, err = f.e.completeMove(f.ctx, a, f.git, f.runs("t1"), note)
	if err == nil || !a.gitChanged {
		t.Fatalf("move accepted: %v", err)
	}
	checkMoveSource(t, f, source)
	if len(f.calls("Carry")) != beforeCarry || len(f.calls("PushCommit")) != beforePush {
		t.Fatal("unexpected carry or push")
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || !bad[1] || !bad[2] {
		t.Fatalf("changed attempts = %v, %v", bad, err)
	}
}

func moveFixture(t *testing.T) (*fixture, *attemptState, *attemptState, moveNote) {
	f := newFixture(t, oneTask(), nil)
	task, source := seedTaskImplementRun(t, f, "t1")
	if err := os.WriteFile(filepath.Join(source.worktree, "kept.txt"), []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	task.Attempt = 2
	a := f.e.newAttempt(task, nil)
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	note, err := f.e.startMove(f.ctx, a, treeSource{attempt: 1, path: source.worktree, branch: source.branch, commit: source.base, base: source.base})
	if err != nil {
		t.Fatal(err)
	}
	return f, source, a, note
}

func checkMoveRestart(t *testing.T, phase string) {
	f, source, a, note := moveFixture(t)
	advanceMoveFixture(t, f, source, a, phase)
	if phase == "after_sync" {
		moveSyncHead(f, "upstream.txt", "new\n")
		if _, err := f.e.mergeIfMoved(f.ctx, f.git, a, a.worktree, note.Base, note.JournalRun); err != nil {
			t.Fatal(err)
		}
	}
	count := len(f.calls("Carry"))
	ok, err := f.e.completeMove(f.ctx, a, f.git, f.runs("t1"), note)
	if err != nil || !ok {
		t.Fatal("move restart failed", phase, err)
	}
	if phase != "before_carry" && len(f.calls("Carry")) != count {
		t.Fatal("carried twice")
	}
	data, err := os.ReadFile(filepath.Join(a.worktree, "kept.txt"))
	if err != nil || string(data) != "kept" {
		t.Fatal("lost carried file", string(data), err)
	}
}

func checkMoveTwoSync(t *testing.T, mode string) {
	f, source, a, note := moveFixture(t)
	advanceMoveFixture(t, f, source, a, "after_owner")
	moveSyncHead(f, "first.txt", "first\n")
	first, err := f.e.mergeIfMoved(f.ctx, f.git, a, a.worktree, note.Base, note.JournalRun)
	if err != nil || first.Outcome != "merged" {
		t.Fatal("first sync", first, err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a = f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(a.worktree, "kept.txt")
	if mode == "conflict" || mode == "wrong_target" {
		target := moveSyncHead(f, "kept.txt", "second\n")
		intent := map[string]any{"journal_run": note.JournalRun, "head": f.treeHead(a.worktree), "target": target, "clean": true}
		if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"inherit_sync_intent": intent}); err != nil {
			t.Fatal(err)
		}
		if mode == "wrong_target" {
			target = moveSyncHead(f, "kept.txt", "other\n")
		}
		makeSyncConflict(t, f, a.worktree, file, target)
	} else {
		moveSyncHead(f, "second.txt", "second\n")
		if mode != "during_complete" {
			second, err := f.e.mergeIfMoved(f.ctx, f.git, a, a.worktree, note.Base, note.JournalRun)
			if err != nil || second.Outcome != "merged" {
				t.Fatal("second sync", second, err)
			}
		}
		if mode == "dirty" {
			if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "wrong_parent" {
			g := f.git.(*fakeGit)
			g.state.mu.Lock()
			w := g.state.worktrees[a.worktree]
			current := g.state.commits[w.head]
			id := g.state.commit([]string{note.Commit, current.parents[1]}, current.files)
			g.state.setHead(a.worktree, id)
			g.state.mu.Unlock()
		}
	}
	assertMoveTwoSyncRestart(t, f, a, note, mode, file)
}

func assertMoveTwoSyncRestart(t *testing.T, f *fixture, a *attemptState, note moveNote, mode, file string) {
	head, branch := f.treeHead(a.worktree), f.branchHead(a.branch)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	carry, capture, push, remove, abort := len(f.calls("Carry")), len(f.calls("Capture")), len(f.calls("PushCommit")), len(f.calls("RemoveWorktree")), len(f.calls("AbortMerge"))
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.completeMove(f.ctx, next, f.git, f.runs("t1"), note)
	if mode == "merged" || mode == "conflict" {
		if err != nil || !ok || f.git.PendingMerge(f.ctx, a.worktree) || f.treeHead(a.worktree) != head || len(f.calls("Carry")) != carry {
			t.Fatal("valid sync restart", mode, ok, err)
		}
		return
	}
	if mode == "during_complete" {
		checkCompletedSecondSync(t, f, next, head, carry, ok, err)
		return
	}
	if err == nil || ok || !next.gitChanged {
		t.Fatal("changed sync accepted", mode, ok, err)
	}
	checkMoveSyncUnchanged(t, f, a, file, before, head, branch)
	checkMoveSyncCalls(t, f, mode, []int{carry, capture, push, remove, abort})
}

func checkCompletedSecondSync(t *testing.T, f *fixture, a *attemptState, before string, carry int, ok bool, err error) {
	if err != nil || !ok || f.treeHead(a.worktree) == before || a.base != f.remoteHead() || len(f.calls("Carry")) != carry {
		t.Fatal("second sync during completion", ok, err)
	}
	if f.fileAt(f.treeHead(a.worktree), "second.txt") != "second\n" {
		t.Fatal("second sync content missing")
	}
}

func checkMoveSyncUnchanged(t *testing.T, f *fixture, a *attemptState, file string, before []byte, head, branch string) {
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(before) || f.treeHead(a.worktree) != head || f.branchHead(a.branch) != branch {
		t.Fatal("changed sync modified", err)
	}
}

func checkMoveSyncCalls(t *testing.T, f *fixture, mode string, before []int) {
	for i, method := range []string{"Carry", "Capture", "PushCommit", "RemoveWorktree", "AbortMerge"} {
		if len(f.calls(method)) != before[i] {
			t.Fatal("changed sync was used", mode, method)
		}
	}
}

func advanceMoveFixture(t *testing.T, f *fixture, source, a *attemptState, phase string) {
	step := map[string]int{"before_carry": 0, "after_carry": 1, "after_rename": 2, "after_move": 3, "after_owner": 4, "after_sync": 4}[phase]
	if step >= 1 {
		if _, err := f.git.Carry(f.ctx, source.worktree, "g1", "t1", 1); err != nil {
			t.Fatal(err)
		}
	}
	if step >= 2 {
		if err := f.git.RenameBranch(f.ctx, source.branch, a.branch); err != nil {
			t.Fatal(err)
		}
	}
	if step >= 3 {
		if err := f.git.MoveWorktree(f.ctx, source.worktree, a.worktree); err != nil {
			t.Fatal(err)
		}
	}
	if step >= 4 {
		if err := f.git.WriteOwner(a.worktree, a.branch); err != nil {
			t.Fatal(err)
		}
		if err := f.git.RemoveOwner(source.worktree); err != nil {
			t.Fatal(err)
		}
	}
}

func checkMoveChanged(t *testing.T, kind string) {
	f, source, a, note := moveFixture(t)
	g := f.git.(*fakeGit)
	switch kind {
	case "head":
		g.state.mu.Lock()
		w := g.state.worktrees[source.worktree]
		id := g.state.commit([]string{w.head}, map[string][]byte{"other": []byte("different")})
		g.state.setHead(source.worktree, id)
		g.state.mu.Unlock()
	case "operation":
		g.state.mu.Lock()
		w := g.state.worktrees[source.worktree]
		w.pending, w.target = true, w.head
		g.state.worktrees[source.worktree] = w
		g.state.mu.Unlock()
	case "file":
		if err := os.WriteFile(filepath.Join(source.worktree, "kept.txt"), []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := f.treeHead(source.worktree)
	branch := f.branchHead(source.branch)
	file, err := os.ReadFile(filepath.Join(source.worktree, "kept.txt"))
	if err != nil {
		t.Fatal(err)
	}
	count := len(f.calls("Carry"))
	_, err = f.e.completeMove(f.ctx, a, f.git, f.runs("t1"), note)
	if err == nil || !a.gitChanged {
		t.Fatalf("changed move accepted: %v", err)
	}
	after, readErr := os.ReadFile(filepath.Join(source.worktree, "kept.txt"))
	if readErr != nil || string(after) != string(file) || f.branchHead(source.branch) != branch || f.treeHead(source.worktree) != before || len(f.calls("Carry")) != count || len(f.calls("PushCommit")) != 0 {
		t.Fatal("changed move modified")
	}
}

func checkConflictFailurePrepare(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	continueAttemptChoices(t, f)

	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			moveSyncHead(f, "base.txt", "upstream\n")
			return writeSubmit("base.txt", "candidate\n"), nil
		case 1:
			path, _ := f.e.taskTree(graph.Task{GoalID: "g1", ID: "t1"}, 1)
			if err := os.WriteFile(filepath.Join(path, "base.txt"), []byte("partial edit\n"), 0600); err != nil {
				t.Fatal(err)
			}
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "No submission."}), nil
		case 2:
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "No submission."}), nil
		default:
			return writeSubmit("base.txt", "resolved\n"), nil
		}
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Status != graph.Done || task.Attempt != 2 {
		t.Fatalf("conflict failure did not continue: %+v %s", task, f.log.String())
	}
	if got := f.fileAt(f.remoteHead(), "base.txt"); got != "resolved\n" {
		t.Fatal("resolved result missing", got)
	}
	foundAbort := false
	for _, run := range f.runs("t1") {
		if run.Attempt != 1 || run.Stage != "implement" {
			continue
		}
		var result attemptRunResult
		if json.Unmarshal([]byte(run.Result), &result) == nil && result.AfterAbort != nil {
			foundAbort = true
		}
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || !foundAbort || len(bad) != 0 {
		t.Fatal("abort continuation marked changed", foundAbort, bad, err)
	}
}

type stopSourceAbortGit struct{ Git }

func (g stopSourceAbortGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	if err != nil {
		return nil, err
	}
	return stopSourceAbortGit{bound}, nil
}
func (g stopSourceAbortGit) AbortMerge(context.Context, string) error { return context.Canceled }

func sourceAbortFixture(t *testing.T, attempt int, phase string) (*fixture, *attemptState, *attemptState) {
	f, _ := newConflictFixture(t)

	source := seedConflictBoundary(t, f)
	seedConflictStop(t, f, source, "after_request")
	if err := f.e.recordTaskGit(f.ctx, source); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, source, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	task := source.task
	task.Attempt = attempt
	a := f.e.newAttempt(task, nil)
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	commit, base := recordedCommit(f.runs("t1"), 1, a.runID)
	old := treeSource{attempt: 1, path: source.worktree, branch: source.branch, commit: commit, base: base}
	if phase == "before" {
		f.e.deps.Git = stopSourceAbortGit{f.git}
	}
	err := f.e.cleanSourceConflict(f.ctx, a, f.e.deps.Git, &old, f.runs("t1"))
	if phase == "before" {
		if err != context.Canceled || !f.git.PendingMerge(f.ctx, source.worktree) {
			t.Fatal("abort did not stop before effect", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	f.e.deps.Git = f.git
	return f, source, a
}

func checkSourceAbortRestart(t *testing.T, attempt int, phase string) {
	f, source, a := sourceAbortFixture(t, attempt, phase)
	if phase == "changed" {
		changeTaskGit(t, f, source.worktree, "merge")
	}
	head, branch := f.treeHead(source.worktree), f.branchHead(source.branch)
	file, err := os.ReadFile(filepath.Join(source.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	aborts, carry := len(f.calls("AbortMerge")), len(f.calls("Carry"))
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if phase != "changed" {
		if err != nil || !ok || f.git.PendingMerge(f.ctx, next.worktree) {
			t.Fatal("normal abort not inherited", ok, err)
		}
		return
	}
	if ok {
		t.Fatal("changed source inherited", err)
	}
	assertChangedAbortTree(t, f, source, head, branch, file, aborts, carry)
}

func assertChangedAbortTree(t *testing.T, f *fixture, source *attemptState, head, branch string, file []byte, aborts, carry int) {
	bad, readErr := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	after, fileErr := os.ReadFile(filepath.Join(source.worktree, "base.txt"))
	if readErr != nil || !bad[1] || fileErr != nil || string(after) != string(file) || f.treeHead(source.worktree) != head || f.branchHead(source.branch) != branch || len(f.calls("AbortMerge")) != aborts || len(f.calls("Carry")) != carry {
		t.Fatal("changed source modified", readErr, fileErr)
	}
}

func conflictPrepareSource(t *testing.T, kind string) (*fixture, *attemptState, treeSource) {
	f, _ := newConflictFixture(t)

	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if kind == "after_abort" {
		designOK(t, f.e.abortConflict(f.ctx, a))
		designOK(t, f.e.closeStage(f.ctx, a, &agent.RunError{Failure: string(graph.ContextOverflow)}, ""))
	} else if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	a.afterAbort = nil
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	runs := f.runs("t1")
	commit, base := recordedCommit(runs, a.task.Attempt, a.runID)
	source := treeSource{attempt: a.task.Attempt, path: a.worktree, branch: a.branch, commit: commit, base: base}
	if err := f.e.cleanSourceConflict(f.ctx, a, f.git, &source, runs); err != nil {
		t.Fatal(err)
	}
	assertConflictAbortRecord(t, f, a, kind)
	return f, a, source
}

func assertConflictAbortRecord(t *testing.T, f *fixture, a *attemptState, kind string) {
	found := false
	if kind == "after_abort" {
		for _, run := range f.runs("t1") {
			if strings.Contains(run.Result, `"after_abort"`) {
				found = true
			}
		}
	} else {
		events, err := f.db.Events(f.ctx, a.runID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if strings.Contains(event.Payload, `"source_abort"`) {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("conflict abort record missing", kind)
	}
}

func prepareCarriedConflict(t *testing.T, f *fixture, a *attemptState, source treeSource, sync bool) string {
	if err := os.WriteFile(filepath.Join(a.worktree, "kept.txt"), []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	tree, _, err := f.git.SubmitTree(f.ctx, a.worktree, source.commit)
	if err != nil {
		t.Fatal(err)
	}
	note := prepareTreeNote{Kind: "adopt", State: taskGitState{Path: source.path, Branch: source.branch, Head: source.commit}, Tree: tree, Base: source.base, Journal: a.runID}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"task_git_prepare": note}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.git.Carry(f.ctx, a.worktree, a.task.GoalID, a.task.ID, a.task.Attempt); err != nil {
		t.Fatal(err)
	}
	wantBase := source.base
	if sync {
		f.write("base.txt", "candidate\n")
		moveSyncHead(f, "upstream.txt", "new\n")
		synced, err := f.e.mergeIfMoved(f.ctx, f.git, a, a.worktree, source.base, a.runID)
		if err != nil || synced.Outcome != "merged" {
			t.Fatal("sync did not merge", synced, err)
		}
		wantBase = f.remoteHead()
	}
	return wantBase
}

func checkPrepareAfterAbort(t *testing.T, kind string, sync bool) {
	f, a, source := conflictPrepareSource(t, kind)
	wantBase := prepareCarriedConflict(t, f, a, source, sync)
	head := f.treeHead(a.worktree)
	a.result = nil
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if err != nil || !ok || next.base != wantBase || f.treeHead(next.worktree) != head {
		t.Fatal("prepare after conflict changed", ok, err, next.base, wantBase)
	}
	data, err := os.ReadFile(filepath.Join(next.worktree, "kept.txt"))
	bad, readErr := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || string(data) != "kept" || readErr != nil || len(bad) != 0 {
		t.Fatal("inherited state changed", string(data), err, bad, readErr)
	}
}

func checkInPlaceSyncConflict(t *testing.T, valid bool) {
	f, a := prepareRestartFixture(t, "after_carry")
	target := moveSyncHead(f, "kept.txt", "upstream\n")
	head := f.treeHead(a.worktree)
	intent := map[string]any{"journal_run": a.runID, "head": head, "target": target, "clean": true}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"inherit_sync_intent": intent}); err != nil {
		t.Fatal(err)
	}
	if !valid {
		target = moveSyncHead(f, "kept.txt", "other\n")
	}
	file := filepath.Join(a.worktree, "kept.txt")
	before := makeSyncConflict(t, f, a.worktree, file, target)
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if !valid {
		if err == nil || ok || !next.gitChanged {
			t.Fatal("wrong prepare sync accepted", err)
		}
		checkRejectedSync(t, f, a.worktree, file, before, head)
		return
	}
	if err != nil || !ok || f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("prepare conflict not restored", err)
	}
	checkPreparedTree(t, f, a, next, "after_carry")
}

func checkPreparedImplement(t *testing.T, phase string, again bool) {
	f, old := prepareRestartFixture(t, phase)
	old.result = nil
	if err := f.e.closeStage(f.ctx, old, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a := f.e.newAttempt(old.task, nil)
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !ok {
		t.Fatal("prepare reentry", ok, err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if again {
		f.e = New(f.e.deps)
		a = f.e.newAttempt(old.task, nil)
		if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
			t.Fatal("prepare after restart", err)
		}
	}
	assertPreparedCapture(t, f, a)
}

func assertPreparedCapture(t *testing.T, f *fixture, a *attemptState) {
	if err := f.e.taskPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal("implement after prepare", err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil || a.candidate == "" {
		t.Fatal("capture after prepare", err)
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal prepare marked changed", bad, err)
	}
}

func checkPrepareRestart(t *testing.T, phase string, valid bool) {
	f, a := prepareRestartFixture(t, phase)
	if !valid {
		changeTaskGit(t, f, a.worktree, "head")
	}
	head, branch := f.treeHead(a.worktree), f.branchHead(a.branch)
	file, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil {
		t.Fatal(err)
	}
	carry, captures, pushes, removals := len(f.calls("Carry")), len(f.calls("Capture")), len(f.calls("PushCommit")), len(f.calls("RemoveWorktree"))
	a.result = nil
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	next := f.e.newAttempt(a.task, nil)
	if err := f.e.openStage(f.ctx, next, "prepare"); err != nil {
		t.Fatal(err)
	}
	ok, err := f.e.adoptTree(f.ctx, next)
	if valid {
		if err != nil || !ok {
			t.Fatalf("%s prepare restart: %v", phase, err)
		}
		checkPreparedTree(t, f, a, next, phase)
		return
	}
	if err == nil || !next.gitChanged || ok {
		t.Fatalf("%s changed tree accepted: %v", phase, err)
	}
	assertPrepareUnchanged(t, f, a, head, branch, file)
	if len(f.calls("Carry")) != carry || len(f.calls("Capture")) != captures || len(f.calls("PushCommit")) != pushes || len(f.calls("RemoveWorktree")) != removals {
		t.Fatal("changed prepare tree was used")
	}
	assertTaskGitChangedNote(t, f)
}

func checkPreparedTree(t *testing.T, f *fixture, old, next *attemptState, phase string) {
	wantBase := old.base
	if phase == "after_sync" {
		wantBase = f.remoteHead()
	}
	if next.base != wantBase {
		t.Fatalf("prepare base=%s want %s", next.base, wantBase)
	}
	if phase != "fresh" {
		data, err := os.ReadFile(filepath.Join(next.worktree, "kept.txt"))
		if err != nil || string(data) != "kept" {
			t.Fatal("prepared changes lost", string(data), err)
		}
	}
	bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1"))
	if err != nil || len(bad) != 0 {
		t.Fatal("normal prepare marked changed", bad, err)
	}
}

func assertPrepareUnchanged(t *testing.T, f *fixture, a *attemptState, head, branch string, file []byte) {
	after, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
	if err != nil || string(after) != string(file) || f.treeHead(a.worktree) != head || f.branchHead(a.branch) != branch {
		t.Fatal("changed prepare tree was modified", err)
	}
}

func prepareRestartFixture(t *testing.T, phase string) (*fixture, *attemptState) {
	f := newFixture(t, oneTask(), nil)
	if phase == "fresh" {
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
			t.Fatal(err)
		}
		if err := f.e.freshTree(f.ctx, a); err != nil {
			t.Fatal(err)
		}
		return f, a
	}
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.recordTaskGit(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "kept.txt"), []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	tree, _, err := f.git.SubmitTree(f.ctx, a.worktree, a.base)
	if err != nil {
		t.Fatal(err)
	}
	note := prepareTreeNote{Kind: "adopt", State: taskGitState{Path: a.worktree, Branch: a.branch, Head: a.base}, Tree: tree, Base: a.base, Journal: a.runID}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"task_git_prepare": note}); err != nil {
		t.Fatal(err)
	}
	if phase != "before_carry" {
		if _, err := f.git.Carry(f.ctx, a.worktree, "g1", "t1", 1); err != nil {
			t.Fatal(err)
		}
	}
	if phase == "after_sync" {
		moveSyncHead(f, "upstream.txt", "new\n")
		if _, err := f.e.mergeIfMoved(f.ctx, f.git, a, a.worktree, a.base, a.runID); err != nil {
			t.Fatal(err)
		}
	}
	return f, a
}

func checkMoveSource(t *testing.T, f *fixture, source *attemptState) {
	data, err := os.ReadFile(filepath.Join(source.worktree, "kept.txt"))
	if err != nil || string(data) != "kept" || f.treeHead(source.worktree) != source.base || f.branchHead(source.branch) != source.base {
		t.Fatalf("source changed: %q %v", data, err)
	}
}
