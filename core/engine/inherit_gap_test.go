package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestInheritDoneBeforePrepareResult(t *testing.T) {
	t.Parallel()
	for name, moved := range map[string]bool{"unchanged": false, "moved": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkDoneBeforeResult(t, moved)
		})
	}
}

func seedDoneBeforeResult(t *testing.T, moved bool) (*fixture, *attemptState, string, string) {
	f := newGitFixture(t, oneTask(), nil)
	task, prior := seedTaskImplementRun(t, f, "t1")
	if err := os.WriteFile(filepath.Join(prior.worktree, "kept.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	outputs := f.e.attemptOutputs(task, 1)
	if err := os.MkdirAll(outputs, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputs, "run.txt"), []byte("out\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, prior.runID, "failed", graph.GateFailed, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 3})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	task = f.task("t1")
	path, branch := f.e.taskTree(task, task.Attempt)
	a := &attemptState{task: task, worktree: path, branch: branch, round: 1}
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	note, err := f.e.startMove(f.ctx, a, treeSource{attempt: 1, branch: prior.branch, commit: prior.base, base: prior.base})
	if err != nil {
		t.Fatal(err)
	}
	if moved {
		f.write("other.txt", "moved\n")
		f.gitCmd("add", "other.txt")
		f.gitCmd("commit", "-qm", "advance integration")
		f.moveMain("HEAD")
	}
	selected := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	if _, _, err := f.e.finishMoveSteps(f.ctx, a, f.git, note); err != nil {
		t.Fatal(err)
	}
	if err := f.e.writeMoveDone(f.ctx, a, note.JournalRun, "inherited"); err != nil {
		t.Fatal(err)
	}
	head, err := f.git.WorktreeHead(f.ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	return f, a, head, selected
}

func checkDoneBeforeResult(t *testing.T, moved bool) {
	f, a, head, selected := seedDoneBeforeResult(t, moved)
	path, branch, task := a.worktree, a.branch, a.task
	// Discard all memory at the precise note/result boundary. The actual a2
	// prepare started with no BaseCommit, not the base supplied by older fixtures.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	closed := runsAt(f.runs("t1"), "prepare")[1]
	if closed.BaseCommit != "" || closed.Result != "" || closed.Status != "interrupted" {
		t.Fatalf("boundary run = %+v", closed)
	}
	a = &attemptState{task: f.task("t1"), worktree: path, branch: branch, round: 1}
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if a.base != selected {
		t.Fatalf("base = %s want %s", a.base, selected)
	}
	got, err := f.git.WorktreeHead(f.ctx, path)
	if err != nil || got != head {
		t.Fatalf("HEAD = %s want %s err=%v", got, head, err)
	}
	for file, want := range map[string]string{filepath.Join(path, "kept.txt"): "kept\n", filepath.Join(f.e.attemptOutputs(task, 2), "run.txt"): "out\n"} {
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatalf("kept file = %q err=%v", data, err)
		}
	}
	runs := f.runs("t1")
	pending, _, err := f.e.openMove(f.ctx, a, runs)
	if err != nil || pending != nil {
		t.Fatalf("durable result did not close journal: %+v %v", pending, err)
	}
}

func TestAnswerStartRunBeforeContinuationNote(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxTotalTokens = 10
	f.deps.Limits.MaxAttempts = 1
	task, asked, base := seedReviewAnswer(t, f)
	resp := response()
	resp.Usage = codex.Usage{Output: 8}
	appendRestartEvent(t, f, asked, "model_response", resp, f.clock.Now())
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 2, Stage: "implement", Worktree: taskWorktree(f, task), BaseCommit: base, CandidateCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	// No continued_from in either events or result: process death just after INSERT.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	a := f.e.continued[taskKey{task.GoalID, task.ID}]
	if a == nil {
		t.Fatalf("answer did not continue: %s", f.log.String())
	}
	if a.entry != "implement" || a.round != 2 || a.continuedFrom != id || a.spentTokens != 8 || a.conversation == nil {
		t.Fatalf("answer entry lost round, conversation or budget: %+v", a)
	}
	reviews, gates := len(runsAt(f.runs("t1"), "review")), len(runsAt(f.runs("t1"), "gate"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[len(req.Items)-1].Text, "# Operator answer", "Which behavior?", "Use option A", "# Findings", "Check behavior")
		result := response(toolCall("read_file", map[string]any{"path": "README.md"}))
		result.Usage = codex.Usage{Output: 8}
		return result, nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	runs := runsAt(f.runs("t1"), "implement")
	last := runs[len(runs)-1]
	if last.Failure != graph.BudgetExhausted || last.Round != 2 || f.provider.count("t1/implementer") != 1 {
		t.Fatalf("budget was not carried: %+v", last)
	}
	if len(runsAt(f.runs("t1"), "review")) != reviews || len(runsAt(f.runs("t1"), "gate")) != gates {
		t.Fatal("answer repeated gate/review")
	}
}

func TestAnswerMissingLinkRequiresAdjacentRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	task, _, base := seedReviewAnswer(t, f)
	finishStage(t, f, task, 2, "implement", "interrupted", graph.Interrupted, "null", base)
	runs := taskAttemptRuns(f.runs("t1"))
	last := len(runs) - 1
	for _, cut := range []string{"round", "stage", "attempt", "main"} {
		t.Run(cut, func(t *testing.T) {
			changed := append([]store.Run(nil), runs...)
			switch cut {
			case "round":
				changed[last-1].Round = 1
			case "stage":
				changed[last-1].Stage = "review"
			case "attempt":
				changed[last-1].Attempt++
			case "main":
				appendRestartEvent(t, f, changed[last].ID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "already requested"}}}, f.clock.Now())
			}
			source, err := f.e.unansweredImplement(f.ctx, changed)
			if err != nil || source != nil {
				t.Fatalf("unsafe %s link = %+v err=%v", cut, source, err)
			}
		})
	}
}

func TestInheritAmbiguousMovedTreePreparesFresh(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"none", "source", "destination"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()

			checkAmbiguousMovedTree(t, cut)
		})
	}
}

func checkAmbiguousMovedTree(t *testing.T, cut string) {
	f, task, base, toPath, toBranch, journal := seedPartialMove(t, "move")
	fromPath, fromBranch := f.e.taskTree(task, 1)
	f.gitCmd("branch", fromBranch, toBranch)
	note := moveNote{From: 1, To: 2, FromBranch: fromBranch, ToBranch: toBranch, Commit: base, JournalRun: journal}
	interruptMoveDrop(t, f, note, fromPath, toPath, cut)
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: id}
	if err := f.e.prepare(f.ctx, a); err != nil {
		t.Fatalf("fresh prepare after ambiguous move: %v log=%s", err, f.log.String())
	}
	if !f.git.Confirmed(f.ctx, toPath, toBranch) {
		t.Fatal("prepare did not create an owned fresh tree")
	}
	head, err := f.git.WorktreeHead(f.ctx, toPath)
	if err != nil || head != base || a.base != base {
		t.Fatalf("fresh tree head=%s base=%s err=%v", head, a.base, err)
	}
	if _, err := os.Stat(filepath.Join(toPath, "kept.txt")); !os.IsNotExist(err) {
		t.Fatalf("ambiguous tree changes survived in fresh tree: %v", err)
	}
	if _, err := os.Stat(fromPath + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("old owner remained after cleanup: %v", err)
	}
	if exists, err := f.git.BranchExists(f.ctx, fromBranch); err != nil || exists {
		t.Fatalf("old branch remained: exists=%v err=%v", exists, err)
	}
	if !journalClosed(t, f, id, journal, "abandoned") {
		t.Fatal("ambiguous journal was not abandoned")
	}
}

func interruptMoveDrop(t *testing.T, f *fixture, note moveNote, fromPath, toPath, cut string) {
	if cut == "none" {
		return
	}
	if err := dropJournalPath(f.ctx, f.git, fromPath, note, fromPath, toPath); err != nil {
		t.Fatal(err)
	}
	owner, err := os.ReadFile(fromPath + ".owner")
	if err != nil || string(owner) != note.FromBranch {
		t.Fatalf("source cleanup discarded ownership evidence: %q %v", owner, err)
	}
	if cut == "destination" {
		if err := dropJournalPath(f.ctx, f.git, toPath, note, fromPath, toPath); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(toPath); !os.IsNotExist(err) {
			t.Fatalf("destination cleanup left checkout: %v", err)
		}
	}
	// A new engine and prepare must finish cleanup using only disk and journal state.
	f.e = New(f.deps)
}

func TestInheritRejectsBrokenOwner(t *testing.T) {
	t.Parallel()
	t.Run("missing", func(t *testing.T) {
		f, task, base, toPath, toBranch, journal := seedPartialMove(t, "note")
		fromPath, _ := f.e.taskTree(task, 1)
		if err := os.Remove(fromPath + ".owner"); err != nil {
			t.Fatal(err)
		}
		rejectOwnerJournal(t, f, task, base, toPath, toBranch, journal)
	})
	t.Run("mismatched", func(t *testing.T) {
		f, task, base, toPath, toBranch, journal := seedPartialMove(t, "note")
		fromPath, _ := f.e.taskTree(task, 1)
		if err := os.WriteFile(fromPath+".owner", []byte("theora/other"), 0600); err != nil {
			t.Fatal(err)
		}
		rejectOwnerJournal(t, f, task, base, toPath, toBranch, journal)
	})
}

func rejectOwnerJournal(t *testing.T, f *fixture, task graph.Task, base, toPath, toBranch string, journal int64) {
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || adopted {
		t.Fatalf("broken owner adopted=%v err=%v log=%s", adopted, err, f.log.String())
	}
	requireText(t, f.log.String(), "worktree ownership does not match journal")
	fromPath, _ := f.e.taskTree(task, 1)
	if _, err := os.Stat(filepath.Join(fromPath, "kept.txt")); err != nil {
		t.Fatalf("unconfirmed tree was removed: %v", err)
	}
	if _, err := os.Stat(toPath); !os.IsNotExist(err) {
		t.Fatalf("broken owner created the destination: %v", err)
	}
	if !journalClosed(t, f, id, journal, "abandoned") {
		t.Fatal("broken owner journal was not abandoned")
	}
}

func TestInheritRecordsSelectedHead(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	task := f.task("t1")
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	fromPath, fromBranch := f.e.taskTree(task, 1)
	if err := f.git.AddWorktree(f.ctx, fromPath, fromBranch, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fromPath, "kept.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	seedOwnedRun(t, f, 1, fromPath, base)
	f.write("other.txt", "moved\n")
	f.gitCmd("add", "other.txt")
	f.gitCmd("commit", "-qm", "move integration head")
	f.moveMain("HEAD")
	selected := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	f.e.afterSelectedHead = func(context.Context, string) {
		f.write("later.txt", "later\n")
		f.gitCmd("add", "later.txt")
		f.gitCmd("commit", "-qm", "advance integration after selection")
		f.moveMain("HEAD")
	}
	task.Attempt = 2
	toPath, toBranch := f.e.taskTree(task, 2)
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !adopted {
		t.Fatalf("adopt = %v %v log=%s", adopted, err, f.log.String())
	}
	later := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	if later == selected {
		t.Fatal("integration did not advance after the merge decision")
	}
	result, _ := a.result.(map[string]any)
	if a.base != selected || result["base_commit"] != selected {
		t.Fatalf("recorded base = %s result %v, want %s (later %s)", a.base, a.result, selected, later)
	}
	if _, err := os.Stat(filepath.Join(toPath, "other.txt")); err != nil {
		t.Fatalf("selected head was not merged: %v", err)
	}
	if _, err := os.Stat(filepath.Join(toPath, "later.txt")); !os.IsNotExist(err) {
		t.Fatalf("later integration head was merged into the tree: %v", err)
	}
}

func TestInheritOutputOnlySurvivesProcessDeath(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, opened := seedTaskImplementRun(t, f, "t1")
	if err := f.db.AppendEvent(f.ctx, opened.runID, "note", `{"output_only":true}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatalf("open output-only run blocked startup: %v", err)
	}
	var closed store.Run
	for _, run := range f.runs("t1") {
		if run.ID == opened.runID {
			closed = run
		}
	}
	if closed.Status != "interrupted" || !strings.Contains(closed.Result, `"output_only":true`) {
		t.Fatalf("open output-only run = %+v", closed)
	}
	if strings.Contains(closed.Result, "continued_from") {
		t.Fatalf("output-only death invented a continuation link: %s", closed.Result)
	}
}

func TestAnswerCompactionOnlyReopens(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	// Observe the continued round's budget failure, not a fresh attempt that
	// Tick may admit immediately after collecting that failure.
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxTotalTokens = 10
	task, asked, base := seedReviewAnswer(t, f)
	resp := response()
	resp.Usage = codex.Usage{Output: 8}
	appendRestartEvent(t, f, asked, "model_response", resp, f.clock.Now())
	link, err := json.Marshal(map[string]any{"continued_from": asked})
	if err != nil {
		t.Fatal(err)
	}
	continued, err := f.db.StartRun(f.ctx, store.Run{
		GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 2, Stage: "implement",
		Worktree: taskWorktree(f, task), BaseCommit: base, CandidateCommit: base, StartedAt: f.clock.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	appendRestartEvent(t, f, continued, agent.ModelRequest, codex.Request{
		Instructions: agent.CheckpointInstructions,
		Items:        []codex.Item{{Kind: "message", Role: "user", Text: "delta"}},
	}, f.clock.Now())
	if err := f.db.FinishRun(f.ctx, continued, "failed", graph.ProviderUnavailable, string(link), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.ProviderUnavailable, MaxAttempts: f.e.deps.Limits.MaxAttempts})
	reviews := len(runsAt(f.runs("t1"), "review"))
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		t.Error("compaction-only failure re-executed review")
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			text := ""
			if len(req.Items) > 0 {
				text = req.Items[len(req.Items)-1].Text
			}
			requireText(t, text, "# Operator answer", "Which behavior?", "Use option A", "Check behavior")
		}
		return writeSubmit("t1.txt", "option A\n"), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") >= 1 || f.provider.count("t1/reviewer") >= 1 })
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "implement")
		return len(runs) > 0 && runs[len(runs)-1].ID != continued && runs[len(runs)-1].Status == "failed"
	})
	if len(runsAt(f.runs("t1"), "review")) != reviews {
		t.Fatal("compaction-only failure re-executed review")
	}
	next := runsAt(f.runs("t1"), "implement")
	last := next[len(next)-1]
	if last.Failure != graph.BudgetExhausted || last.Round != 2 {
		t.Fatalf("carried budget was cleared: %+v", last)
	}
	var result struct {
		ContinuedFrom int64 `json:"continued_from"`
	}
	if err := json.Unmarshal([]byte(last.Result), &result); err != nil || result.ContinuedFrom != continued {
		t.Fatalf("continued_from = %+v result %s", result, last.Result)
	}
}
