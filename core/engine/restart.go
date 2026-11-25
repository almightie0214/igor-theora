package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type attemptRunResult struct {
	FailureItems    []gate.FailureItem `json:"failure_items"`
	AttemptEnd      *attemptEnd        `json:"attempt_end"`
	BaseCommit      string             `json:"base_commit"`
	CandidateCommit string             `json:"candidate_commit"`
	Output          string             `json:"output"`
	Findings        []agent.Finding    `json:"findings"`
	Verdict         string             `json:"verdict"`
	Continue        *mergedNext        `json:"continue"`
	AfterAbort      *mergedNext        `json:"after_abort"`
	Synced          *syncedTree        `json:"synced"`
}

func implementEntry(a *attemptState) bool {
	return a == nil || a.entry == "" || a.entry == "implement"
}

// resumeEntry names where an attempt without a job starts again, reading only run rows.
func resumeEntry(task graph.Task, runs []store.Run, pendingChoice int64) string {
	if task.Attempt == 0 {
		return ""
	}
	if _, ok := resumePrepare(runs); !ok {
		return ""
	}
	if pendingChoice != 0 {
		return "attempt_choice"
	}
	last, ok := resumeLast(runs)
	if !ok {
		return ""
	}
	// A split keeps the attempt number and returns the Task to pending, so the exhausted root is still the last row
	// once its prerequisite Tasks are done. That worktree belongs to the dead attempt and never implemented the
	// integration obligation the split appended, so the attempt prepares a new worktree and implements from round one.
	// A running or paused Task keeps its recorded stage: its failure has no applied choice yet, so the job still
	// resolves the retry or split that the contract requires.
	if (task.Status == graph.Pending || task.Status == graph.ReadyStatus) && exhaustedRoot(last) {
		return ""
	}
	return resumeStageEntry(task, runs, last)
}

func resumeStageEntry(task graph.Task, runs []store.Run, last store.Run) string {
	if loopEnd(last) {
		return "loop"
	}
	// A fix round, including a stopped merged-tree gate whose Continue names the tree it was checking, implements.
	if fixRoundEnd(last) {
		return "implement"
	}
	if last.Stage == "merge" {
		return "merge_confirm"
	}
	// The caller confirmed a stored answer for this wait.
	if task.Status == graph.Paused && task.PauseReason == graph.AnswerWait {
		return "implement"
	}
	if entry := resumeImplementEntry(last); entry != "" {
		return entry
	}
	if last.Round == 1 && !resumeCaptured(runs) {
		return "implement"
	}
	return "capture"
}

func resumeImplementEntry(run store.Run) string {
	if run.Stage != "implement" {
		return ""
	}
	if run.Status == "succeeded" || run.Status == "interrupted" {
		if submit, err := storedImplementSubmit(run); err == nil && submit != nil {
			return "capture"
		}
	}
	if sameAsInterrupted(run) {
		return "implement"
	}
	return ""
}

// A repeated prepare describes the current worktree; the last successful one owns the attempt base.
func resumePrepare(runs []store.Run) (store.Run, bool) {
	var prepare store.Run
	found := false
	for _, run := range runs {
		if run.Stage == "prepare" && run.Status == "succeeded" {
			prepare, found = run, true
		}
	}
	return prepare, found
}

// Auxiliary roots describe the Task but not its attempt result, and the latest root names the stage that died.
func resumeLast(runs []store.Run) (store.Run, bool) {
	var last store.Run
	found := false
	for _, run := range runs {
		if store.AttemptExecutionRoot(run) {
			last, found = run, true
		}
	}
	return last, found
}

// A publication-unknown merge is confirmed from its record, so it is not an exhausted attempt.
func exhaustedRoot(run store.Run) bool {
	exhausted, err := store.ExhaustedFailure(run)
	return err == nil && exhausted
}

func resumeCaptured(runs []store.Run) bool {
	for _, run := range runs {
		if run.Stage == "capture" {
			return true
		}
	}
	return false
}

// resumeBase prefers the recorded column and falls back to the run result, which names the base a prepare produced.
func resumeBase(run store.Run) string {
	if run.BaseCommit != "" {
		return run.BaseCommit
	}
	var value attemptRunResult
	if json.Unmarshal(normalizeResult(run.Result), &value) != nil {
		return ""
	}
	return value.BaseCommit
}

// A capture needs the submission that produced its candidate. An interrupted implement may have finished submitting.
func resumeSubmit(runs []store.Run) *agent.Submit {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "implement" || !store.AttemptExecutionRoot(run) || (run.Status != "succeeded" && run.Status != "interrupted") {
			continue
		}
		submit, err := storedImplementSubmit(run)
		if err != nil || submit != nil || run.Status == "succeeded" {
			return submit
		}
	}
	return nil
}

// The implement result contains an accepted Submit only if the implementer reached submit, regardless of stage status.
func storedImplementSubmit(run store.Run) (*agent.Submit, error) {
	var submit agent.Submit
	if err := json.Unmarshal(normalizeResult(run.Result), &submit); err != nil {
		return nil, fmt.Errorf("decode implement run %d: %w", run.ID, err)
	}
	if submit.Summary == "" {
		return nil, nil
	}
	return &submit, nil
}

// resume restores an open attempt from its run rows so the job starts again at the recorded stage.
// A nil state means the attempt starts from prepare.
func (e *Engine) resume(ctx context.Context, task graph.Task) (*attemptState, error) {
	if task.Attempt == 0 {
		return nil, nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	pending, err := e.deps.Store.PendingAttemptChoice(ctx, ref(task))
	if err != nil {
		return nil, err
	}
	entry := resumeEntry(task, runs, pending)
	last, found := resumeLast(runs)
	// A restart discards the dead implement conversation, so its input deliveries return to the queue. The
	// failure-choice entry keeps them: that job runs a child and never reopens an implementation.
	if found && entry != "attempt_choice" && last.Stage == "implement" && last.Status != "succeeded" {
		if err := e.deps.Store.ReleaseTaskInputs(ctx, []int64{last.ID}); err != nil {
			return nil, err
		}
	}
	if entry == "" {
		return nil, nil
	}
	a := e.newAttempt(task, nil)
	if a.compareErr != nil {
		return nil, a.compareErr
	}
	if entry == "attempt_choice" || entry == "loop" {
		a.entry, a.choiceSource = entry, pending
		if entry == "loop" {
			a.choiceSource = last.ID
		}
		return a, nil
	}
	return a, e.restoreResumedContext(ctx, a, runs, entry, last)
}

func (e *Engine) restoreResumedContext(ctx context.Context, a *attemptState, runs []store.Run, entry string, last store.Run) error {
	prepare, _ := resumePrepare(runs)
	// A base moved by the interrupted capture synchronization is restored by repeating it.
	a.entry, a.round, a.base, a.candidate = entry, last.Round, resumeBase(last), last.CandidateCommit
	if entry == "implement" && fixRoundEnd(last) {
		a.round++
	}
	a.packetBase = resumeBase(prepare)
	// A capture repeats the submission of its implement run.
	a.submit = resumeSubmit(runs)
	if err := e.historyBefore(ctx, a, prepare.ID); err != nil {
		return err
	}
	lineage, err := e.attemptReviewLineage(ctx, a.task, runs, 0)
	if err != nil {
		return err
	}
	a.fromReview, a.findings = lineage.runID != 0, lineage.findings
	if err := e.restoreRoundFeedback(a, runs); err != nil {
		return err
	}
	return e.taskPacket(ctx, a)
}

// resumeTree judges the owned worktree once at the start of an implement or capture entry.
// A true result means the attempt starts again from prepare with a new worktree.
func (e *Engine) resumeTree(ctx context.Context, a *attemptState) (bool, error) {
	// A capture repeats the submission of its implement; without one the recorded stage cannot continue.
	if a.entry == "capture" && a.submit == nil {
		return e.replaceResumedTree(ctx, a, fmt.Errorf("capture submission missing"))
	}
	// The tree itself must still be the one this attempt owns. Ownership is read and compared as a value, so a
	// mismatch replaces the tree while a failed read only defers to the next start.
	cause, err := e.resumedTreeMismatch(ctx, a)
	if err != nil {
		return false, err
	}
	if cause != nil {
		return e.replaceResumedTree(ctx, a, cause)
	}
	state, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		// Ownership matched, so what failed here is the read; the job ends and the next start asks again.
		return false, err
	}
	if len(state.Operations) == 0 {
		return false, nil
	}
	if len(state.Operations) != 1 || !strings.HasPrefix(state.Operations[0], "MERGE_HEAD=") {
		return e.replaceResumedTree(ctx, a, fmt.Errorf("worktree has %v", state.Operations))
	}
	if a.base != "" && state.Operations[0] == "MERGE_HEAD="+a.base {
		if a.entry == "capture" {
			return false, e.restoreCaptureConflict(ctx, a)
		}
		return false, nil
	}
	return false, e.abortResumedMerge(ctx, a)
}

func (e *Engine) restoreCaptureConflict(ctx context.Context, a *attemptState) error {
	if a.round <= 1 {
		return nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	r, ok := previousRoundRun(runs, a.round)
	if !ok {
		return nil
	}
	next := conflictContinue(r)
	if next == nil || next.Base != a.base {
		return nil
	}
	return applyConflictNext(a, r)
}

func (e *Engine) abortResumedMerge(ctx context.Context, a *attemptState) error {
	// Work left in an unrelated merge is kept as a patch before aborting.
	if err := e.salvageResumed(ctx, a); err != nil {
		return err
	}
	if err := e.noteAbortedImplementMerge(ctx, a); err != nil {
		return err
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	if err := repo.AbortMerge(ctx, a.worktree); err != nil {
		return err
	}
	if a.entry != "implement" {
		a.entry = "capture"
	}
	return nil
}

func (e *Engine) noteAbortedImplementMerge(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	last, ok := resumeLast(runs)
	if !ok || last.Stage != "implement" {
		return nil
	}
	return e.writeNote(ctx, last.ID, map[string]any{"merge_aborted": true})
}

// resumedTreeMismatch reports why the recorded worktree is not this attempt's own, or nil when it still is.
// The comparison is against the recorded branch, so a mismatch is a value and a failed read stays an error.
func (e *Engine) resumedTreeMismatch(ctx context.Context, a *attemptState) (error, error) {
	registered, owner, err := e.deps.Git.Registration(ctx, a.worktree)
	if err != nil {
		return nil, err
	}
	if registered != a.branch || owner != a.branch {
		return fmt.Errorf("worktree registration %q owner %q for %q", registered, owner, a.branch), nil
	}
	return nil, nil
}

// replaceResumedTree keeps the changes of a worktree that cannot be resumed, then removes it.
func (e *Engine) replaceResumedTree(ctx context.Context, a *attemptState, cause error) (bool, error) {
	e.deps.Logger.Warn("restart tree replaced", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "reason", cause.Error())
	if err := e.salvageResumed(ctx, a); err != nil {
		return false, err
	}
	return true, e.removeTaskTree(ctx, a.worktree, a.branch)
}

// salvageResumed keeps the worktree changes on the run that owned them and records where they went.
func (e *Engine) salvageResumed(ctx context.Context, a *attemptState) error {
	path, err := e.salvage(ctx, a)
	if err != nil || path == "" {
		return err
	}
	e.deps.Logger.Warn("restart salvage", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "path", path)
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	if last, ok := resumeLast(runs); ok {
		return e.writeNote(ctx, last.ID, map[string]any{"salvage_patch": path})
	}
	return nil
}

// prepareFromScratch restarts the same attempt in a new worktree.
func (a *attemptState) prepareFromScratch() {
	job, compare, compareErr := a.job, a.compare, a.compareErr
	*a = attemptState{task: a.task, compare: compare, compareErr: compareErr, round: 1, worktree: a.worktree, branch: a.branch, job: job}
}

// confirmPublication finishes a merge whose push the dead process may already have completed.
func (e *Engine) confirmPublication(ctx context.Context, a *attemptState) (string, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return "", err
	}
	return e.stoppedPublication(ctx, a.task, runs)
}

// Filter before allocating slots so a deferred gate cannot displace a fresh implementation.
func (e *Engine) switchCandidates(ctx context.Context, candidates []graph.TaskRef) ([]graph.TaskRef, error) {
	if !e.pendingSwitch() {
		return candidates, nil
	}
	var out []graph.TaskRef
	for _, r := range candidates {
		if r.ID == "goal-review" {
			e.switchHeld = append(e.switchHeld, r.GoalID+"/"+r.ID)
			continue
		}
		task, err := e.deps.Store.Task(ctx, r)
		if err != nil {
			return nil, err
		}
		// An open attempt resumes from its own runs after the replacement.
		if task.Attempt == 0 {
			out = append(out, r)
		} else {
			e.switchHeld = append(e.switchHeld, r.GoalID+"/"+r.ID)
		}
	}
	return out, nil
}

func (e *Engine) interruptOpenRuns(ctx context.Context, task graph.Task) error {
	runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, string(normalizeResult(run.Result)), e.deps.Clock.Now()); err != nil {
			return err
		}
	}
	return nil
}

// A missing run result becomes JSON null so field updates can be recorded after a process death before FinishRun.
func normalizeResult(data string) []byte {
	if data == "" {
		return []byte("null")
	}
	return []byte(data)
}
