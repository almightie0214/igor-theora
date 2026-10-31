package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) Reset(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reset {
		return nil
	}
	if len(e.active) != 0 {
		return errors.New("cannot reset active attempts")
	}
	return e.resetTasks(ctx)
}

func (e *Engine) resetTasks(ctx context.Context) error {
	if err := validateDeps(e.deps); err != nil {
		return err
	}
	if _, err := e.mainRemote(ctx); err != nil {
		return err
	}
	if err := e.deps.Store.ActivateTaskInputs(ctx); err != nil {
		return err
	}
	if err := e.deps.Store.ActivateAttemptChoices(ctx); err != nil {
		return err
	}
	e.resetRunTemp(ctx)
	if err := e.resetAssetState(ctx); err != nil {
		return err
	}
	if err := e.resetSideRuns(ctx); err != nil {
		return err
	}
	if err := e.interruptPausedComparisons(ctx); err != nil {
		return err
	}
	if err := e.resetRunningTasks(ctx); err != nil {
		return err
	}
	if _, err := e.deps.Git.PrepareIntegration(ctx); err != nil {
		return err
	}
	if err := e.resetTaskQuestions(ctx); err != nil {
		return err
	}
	e.reset = true
	return nil
}

func (e *Engine) resetRunningTasks(ctx context.Context) error {
	tasks, err := e.deps.Store.RunningTasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if err := e.interruptOpenRuns(ctx, task); err != nil {
			return err
		}
	}
	for _, task := range tasks {
		choice, choiceErr := e.attemptReturnEntry(ctx, task)
		if choiceErr != nil {
			e.deps.Logger.Warn("attempt choice reset", "task", task.GoalID+"/"+task.ID, "reason", choiceErr.Error())
			e.continued[taskKey{task.GoalID, task.ID}] = &attemptState{task: task, entry: "attempt_choice", choiceBlocked: true}
			continue
		}
		if choice != nil {
			e.continued[taskKey{task.GoalID, task.ID}] = choice
			continue
		}
		a, err := e.restartAttempt(ctx, task)
		if err != nil {
			e.deps.Logger.Warn("restart reset", "task", task.GoalID+"/"+task.ID, "attempt", task.Attempt, "reason", err.Error())
		}
		if a != nil && err == nil {
			e.continued[taskKey{task.GoalID, task.ID}] = a
			continue
		}
		// A failed restart leaves the worktree for the next prepare to judge.
		if err := e.transition(ctx, task, graph.Event{Kind: graph.Reset}); err != nil {
			return err
		}
	}
	return nil
}

// Manual cold startup pauses comparisons before the child exists; their open runs still need the process-death close, including event provenance.
// Do not put these Tasks into the running restart loop or admit them.
func (e *Engine) interruptPausedComparisons(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status != graph.Paused || task.Compare == "" {
			continue
		}
		if err := e.interruptOpenRuns(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

// Slot-free runs need initialization independently of running Task attempts.
func (e *Engine) resetSideRuns(ctx context.Context) error {
	for _, reset := range []func(context.Context) error{e.resetLanes, e.resetWatch, e.resetBrief, e.resetDesigner, e.resetRetro, e.resetCheck, e.resetGrade, e.resetWiki, e.resetMaestro, e.resetCurator, e.resetGoalReview} {
		if err := reset(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Historical coordination rows are closed without interpreting results or changing Task state.
func (e *Engine) resetMaestro(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		runs, err := e.deps.Store.MaestroRuns(ctx, ref(task))
		if err != nil {
			return err
		}
		for _, run := range runs {
			if run.Status != "running" {
				continue
			}
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only paths computed from the validated task identity are eligible for deletion.
func (e *Engine) removePriorTrees(ctx context.Context, task graph.Task) error {
	runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
	if err != nil {
		return err
	}
	bad, err := e.changedTaskAttempts(ctx, runs)
	if err != nil {
		return err
	}
	seen := make(map[int]bool)
	for _, run := range append(runs, store.Run{Attempt: task.Attempt}) {
		if run.Stage == "maestro" || seen[run.Attempt] || bad[run.Attempt] {
			continue
		}
		seen[run.Attempt] = true
		path, branch := e.taskTree(task, run.Attempt)
		if err := errors.Join(os.RemoveAll(e.attemptOutputs(task, run.Attempt)), e.removeTaskTree(ctx, path, branch)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) removeTaskTree(ctx context.Context, path, branch string) error {
	if _, err := os.Lstat(path + ".owner"); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return e.deps.Git.RemoveWorktree(ctx, path, branch)
}

func (e *Engine) cleanAdoptSource(ctx context.Context, a *attemptState, repo Git, source *treeSource, runs []store.Run) error {
	previous := *source
	handled, err := e.cleanCaptureAbort(ctx, a, repo, source, runs)
	if err != nil {
		return err
	}
	if !handled {
		if err := e.cleanSourceConflict(ctx, a, repo, source, runs); err != nil {
			return err
		}
	}
	if handled {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	events, err := e.deps.Store.Events(ctx, a.runID)
	if err != nil {
		return err
	}
	aborted := false
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var value struct {
			Abort *sourceAbortNote `json:"task_git_abort"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
			return err
		}
		if value.Abort != nil && value.Abort.Attempt == source.attempt {
			aborted = true
		}
	}
	source.commit = previous.commit
	if !aborted {
		source.base = previous.base
	}
	return nil
}

func (e *Engine) sourceTransitions(ctx context.Context, a *attemptState, runs []store.Run, attempt int, state *taskGitState, id int64) (*taskGitState, int64, error) {
	id = applySourceCapture(state, runs, attempt, id)
	state, id, err := e.sourceAbortState(ctx, a, runs, attempt, state, id)
	if err != nil {
		return nil, id, err
	}
	return e.prepareSourceState(ctx, a, runs, attempt, state, id)
}

func applySourceCapture(state *taskGitState, runs []store.Run, attempt int, id int64) int64 {
	for _, run := range runs {
		if run.Attempt != attempt || run.ID < id {
			continue
		}
		var result struct {
			AfterAbort *mergedNext `json:"after_abort"`
		}
		if json.Unmarshal([]byte(run.Result), &result) == nil && result.AfterAbort != nil {
			state.Head, state.Operations = result.AfterAbort.Candidate, nil
			id = run.ID
			continue
		}
		if run.ID == id || (run.Stage != "capture" && run.Stage != "merge") {
			continue
		}
		if next := conflictContinue(run); next != nil && run.Stage == "capture" && next.Kind == "conflict" {
			state.Head, state.Operations = next.PreviousCandidate, []string{"MERGE_HEAD=" + next.Base}
			id = run.ID
		}
		if run.Status == "succeeded" {
			if head, ok := recordedOnRun(run); ok {
				state.Head, state.Operations = head, nil
				id = run.ID
			}
		}
	}
	return id
}

type sourceAbortNote struct {
	Attempt int          `json:"attempt"`
	Before  taskGitState `json:"before"`
}

func (e *Engine) recordSourceAbort(ctx context.Context, a *attemptState, repo Git, source *treeSource, next mergedNext) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return err
	}
	expected, id, _, err := e.taskGitNotes(ctx, runs, source.attempt, 0)
	if err != nil {
		return err
	}
	if expected == nil {
		expected, _ = e.recordedSourceState(a, runs, source.attempt)
		id = 0
	}
	id = applySourceCapture(expected, runs, source.attempt, id)
	expected, _, err = e.sourceAbortState(ctx, a, runs, source.attempt, expected, id)
	if err != nil {
		return err
	}
	if a.stage == "capture" && source.attempt == a.task.Attempt {
		expected, err = e.captureAbortState(ctx, a, expected, a.runID, next.PreviousCandidate, next.Base)
		if err != nil {
			actual, readErr := repo.TaskState(ctx, source.path, source.branch)
			return e.markTaskGit(ctx, a, a.runID, expected, actual, errors.Join(err, readErr))
		}
	}
	actual, err := repo.TaskState(ctx, source.path, source.branch)
	if err == nil && !validSourceAbort(source, next, expected, actual) {
		err = fmt.Errorf("source abort state does not match recorded conflict")
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		copy := *a
		copy.task.Attempt, copy.worktree, copy.branch = source.attempt, source.path, source.branch
		marked := e.markTaskGit(ctx, &copy, a.runID, expected, actual, err)
		if source.attempt == a.task.Attempt {
			a.gitChanged = true
		}
		return marked
	}
	return e.writeNote(ctx, a.runID, map[string]any{
		"source_abort":   &mergedNext{Base: next.PreviousBase, Candidate: next.PreviousCandidate},
		"task_git_abort": sourceAbortNote{Attempt: source.attempt, Before: *expected},
	})
}

type prepareTreeNote struct {
	Kind    string       `json:"kind"`
	State   taskGitState `json:"state"`
	Tree    string       `json:"tree,omitempty"`
	Base    string       `json:"base"`
	Journal int64        `json:"journal"`
}

func sourcePathPresent(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if !os.IsNotExist(err) {
		return false, err
	}
	_, err = os.Lstat(path + ".owner")
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func (e *Engine) continuePrepareTree(ctx context.Context, a *attemptState, repo Git, runs []store.Run, source *treeSource, note *prepareTreeNote) (bool, error) {
	state, _, err := e.prepareSourceState(ctx, a, runs, source.attempt, &note.State, note.Journal)
	if err != nil {
		return false, err
	}
	source.commit, source.base = state.Head, note.Base
	if note.Kind == "fresh" {
		a.base = note.Base
		a.gitExpected = state
		if err := e.recordTaskGit(ctx, a); err != nil {
			return false, err
		}
		a.result = map[string]string{"base_commit": note.Base, "head_commit": state.Head}
		return true, nil
	}
	if state.Head == note.State.Head {
		return false, nil
	}
	move := moveNote{Commit: note.State.Head, Tree: note.Tree, JournalRun: note.Journal}
	matched, err := e.checkMoveSync(ctx, a, repo, move, source.path, state.Head)
	if err != nil || !matched {
		return false, err
	}
	parents, err := repo.CommitParents(ctx, state.Head)
	if err != nil {
		return false, err
	}
	source.base = parents[1]
	return false, nil
}

func (e *Engine) pendingPrepareTree(ctx context.Context, a *attemptState, runs []store.Run, attempt int) (*prepareTreeNote, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID == a.runID || run.Attempt != attempt || run.Stage != "prepare" {
			continue
		}
		if run.Status == "succeeded" {
			return nil, nil
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for j := len(events) - 1; j >= 0; j-- {
			if events[j].Kind != "note" {
				continue
			}
			var value struct {
				Prepare *prepareTreeNote `json:"task_git_prepare"`
			}
			if err := json.Unmarshal([]byte(events[j].Payload), &value); err != nil {
				return nil, err
			}
			if value.Prepare != nil {
				return value.Prepare, nil
			}
		}
	}
	return nil, nil
}

func (e *Engine) prepareSourceState(ctx context.Context, a *attemptState, runs []store.Run, attempt int, state *taskGitState, id int64) (*taskGitState, int64, error) {
	note, err := e.pendingPrepareTree(ctx, a, runs, attempt)
	if err != nil || note == nil {
		return state, id, err
	}
	path, branch := e.taskTree(a.task, attempt)
	copy := *a
	copy.task.Attempt, copy.worktree, copy.branch = attempt, path, branch
	actual, err := e.prepareActualState(ctx, &copy, *note)
	if err != nil {
		if ctx.Err() != nil {
			return nil, id, ctx.Err()
		}
		marked := e.markTaskGit(ctx, &copy, note.Journal, &note.State, actual, err)
		if attempt == a.task.Attempt {
			a.gitChanged = true
		}
		return nil, id, marked
	}
	return &taskGitState{Path: path, Branch: branch, Head: actual.Head}, note.Journal, nil
}

func (e *Engine) prepareActualState(ctx context.Context, a *attemptState, note prepareTreeNote) (gitops.TaskState, error) {
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		return actual, err
	}
	if note.State.Path != a.worktree || note.State.Branch != a.branch {
		return actual, fmt.Errorf("prepare ownership does not match")
	}
	if len(actual.Operations) != 0 && note.Kind == "adopt" {
		move := moveNote{Commit: note.State.Head, Tree: note.Tree, JournalRun: note.Journal}
		if err := e.abortMoveSync(ctx, a, e.deps.Git, move, a.worktree, actual); err != nil {
			return actual, err
		}
		actual, err = e.deps.Git.TaskState(ctx, a.worktree, a.branch)
		if err != nil {
			return actual, err
		}
	}
	if len(actual.Operations) != 0 {
		return actual, fmt.Errorf("prepare operations do not match")
	}
	return actual, e.checkPrepareTree(ctx, a, note, actual.Head)
}

func (e *Engine) checkPrepareTree(ctx context.Context, a *attemptState, note prepareTreeNote, head string) error {
	if note.Kind == "fresh" {
		dirty, err := e.deps.Git.Dirty(ctx, a.worktree)
		if err != nil {
			return err
		}
		if dirty || head != note.State.Head {
			return fmt.Errorf("fresh tree changed")
		}
		return nil
	}
	if note.Kind != "adopt" || note.Tree == "" {
		return fmt.Errorf("prepare expectation missing")
	}
	move := moveNote{Commit: note.State.Head, Tree: note.Tree, JournalRun: note.Journal}
	if head == note.State.Head {
		tree, _, err := e.deps.Git.SubmitTree(ctx, a.worktree, head)
		if err != nil {
			return err
		}
		if tree != note.Tree {
			return fmt.Errorf("prepare tree changed")
		}
		return nil
	}
	matched, err := e.checkMoveSync(ctx, a, e.deps.Git, move, a.worktree, head)
	if err != nil || matched {
		return err
	}
	return checkCarriedMove(ctx, e.deps.Git, move, a.worktree, head)
}

func (e *Engine) salvage(ctx context.Context, a *attemptState) (string, error) {
	if a.base == "" {
		return "", nil
	}
	if _, err := os.Stat(a.worktree); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	path := filepath.Join(e.deps.ProjectPath, ".theora", "salvage", filepath.Base(a.worktree)+".patch")
	_, err := e.deps.Git.Salvage(ctx, a.worktree, a.base, path)
	return path, err
}

func (e *Engine) history(ctx context.Context, a *attemptState) error {
	return e.historyBefore(ctx, a, 0)
}

func (e *Engine) historyBefore(ctx context.Context, a *attemptState, before int64) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return err
	}
	var previous agent.PreviousAttempt
	for _, run := range runs {
		if run.ID == a.runID || before != 0 && run.ID >= before {
			continue
		}
		if err := e.operatorAnswer(ctx, a, run.ID); err != nil {
			return err
		}
		if run.Stage == "maestro" {
			continue
		}
		if err := e.readHistoryRun(ctx, a, run, &previous); err != nil {
			return err
		}
	}
	if previous.Failure != "" {
		a.packet.Previous = &previous
	}
	return nil
}

func (e *Engine) readHistoryRun(ctx context.Context, a *attemptState, run store.Run, previous *agent.PreviousAttempt) error {
	switch run.Failure {
	case graph.Interrupted:
		return nil
	case graph.ProviderUnavailable, graph.ProviderRejected:
		return e.readProviderHistory(a, run, previous)
	}
	var value struct {
		Summary      string          `json:"summary"`
		Findings     []agent.Finding `json:"findings"`
		SalvagePatch string          `json:"salvage_patch"`
		Output       string          `json:"output"`
	}
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return fmt.Errorf("decode previous run: %w", err)
		}
	}
	switch run.Stage {
	case "implement":
		previous.Summary = value.Summary
	case "review":
		previous.Findings = value.Findings
	case "gate":
		previous.GateOutput = value.Output
	}
	if run.Failure != "" {
		previous.Failure = string(run.Failure)
	}
	if value.SalvagePatch != "" {
		patch, err := readPatch(value.SalvagePatch)
		if err != nil {
			e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
				"run", run.ID, "stage", run.Stage, "path", value.SalvagePatch, "error", err)
		}
		previous.SalvagePatch = patch
	}
	return nil
}

func (e *Engine) readProviderHistory(a *attemptState, run store.Run, previous *agent.PreviousAttempt) error {
	var value struct {
		SalvagePatch string `json:"salvage_patch"`
	}
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return fmt.Errorf("decode previous run: %w", err)
		}
	}
	if previous.Failure == "" {
		previous.Failure = string(run.Failure)
	}
	if value.SalvagePatch == "" {
		return nil
	}
	patch, err := readPatch(value.SalvagePatch)
	if err != nil {
		e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
			"run", run.ID, "stage", run.Stage, "path", value.SalvagePatch, "error", err)
	}
	previous.SalvagePatch = patch
	return nil
}

func (e *Engine) operatorAnswer(ctx context.Context, a *attemptState, runID int64) error {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			budgetNote
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return err
		}
		if note.Grant != nil {
			a.packet.Operator = &agent.OperatorAnswer{Answer: note.Grant.Reason, Question: "budget granted"}
		}
		if note.Action != nil && note.Action.Action == "retry" {
			a.packet.Operator = &agent.OperatorAnswer{Answer: "retry — " + note.Action.Reason}
		}
	}
	return nil
}

func readPatch(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open previous patch: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 200*1024+1))
	if err != nil {
		return "", fmt.Errorf("read previous patch: %w", err)
	}
	if len(data) > 200*1024 {
		return strings.ToValidUTF8(string(data[:200*1024]), "") + "\n[truncated]", nil
	}
	return string(data), nil
}
