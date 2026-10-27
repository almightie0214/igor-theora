package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type captureSyncNote struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Candidate string `json:"candidate"`
}

type syncedTree struct {
	Base      string `json:"base"`
	Candidate string `json:"candidate"`
}

func readCaptureSync(events []store.Event) *captureSyncNote {
	var latest *captureSyncNote
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var value struct {
			Sync *captureSyncNote `json:"capture_sync"`
		}
		if json.Unmarshal([]byte(event.Payload), &value) == nil && value.Sync != nil {
			latest = value.Sync
		}
	}
	return latest
}

func (e *Engine) capture(ctx context.Context, a *attemptState) error {
	e.recordRelevantUsed(ctx, a)
	if interrupted, err := e.interruptedCaptureAbort(ctx, a); interrupted || err != nil {
		return err
	}
	if a.captureSync != nil {
		return e.finishCaptureSync(ctx, a, *a.captureSync)
	}
	if err := e.captureCandidate(ctx, a); err != nil {
		return err
	}
	if unchangedMergedCapture(a) {
		return nil
	}
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return err
	}
	if head == a.base {
		return nil
	}
	return e.finishCaptureSync(ctx, a, captureSyncNote{From: a.base, To: head, Candidate: a.candidate})
}

// Every replacement capture writes the same intent before touching the worktree, so another interruption follows the same path.
func (e *Engine) finishCaptureSync(ctx context.Context, a *attemptState, note captureSyncNote) error {
	if err := e.checkStoredTaskGit(ctx, a); err != nil {
		return err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"capture_sync": note}); err != nil {
		return err
	}
	state, err := e.checkCaptureSyncState(ctx, a, note)
	if err != nil {
		return err
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	head := state.Head
	a.base, a.candidate = note.From, note.Candidate
	if err := e.checkBudgetCandidate(ctx, a); err != nil {
		return err
	}
	a.captureSync = nil
	if head != note.Candidate {
		return e.acceptSyncedCapture(ctx, a, repo, note, state)
	}
	files, err := mergeCaptureHead(ctx, repo, a, note.To)
	if err != nil {
		return err
	}
	if len(files) != 0 || repo.PendingMerge(ctx, a.worktree) {
		// Keep the old base and C even at the cap, for abort/salvage/next prepare.
		a.conflictTree = &mergedTree{Next: mergedNext{Base: note.To, PreviousBase: note.From, PreviousCandidate: note.Candidate}, Round: a.round}
		return e.openConflict(ctx, a, note.To, files, nil)
	}
	head, err = repo.WorktreeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	e.applySyncedCapture(a, note.To, head)
	return nil
}

func (e *Engine) acceptSyncedCapture(ctx context.Context, a *attemptState, repo Git, note captureSyncNote, state gitops.TaskState) error {
	expected := &taskGitState{Path: a.worktree, Branch: a.branch, Head: note.Candidate}
	parents, err := repo.CommitParents(ctx, state.Head)
	if err == nil && (!slices.Equal(parents, []string{note.Candidate, note.To}) || len(state.Operations) != 0) {
		err = fmt.Errorf("capture sync HEAD does not match intent")
	}
	if err == nil {
		var dirty bool
		dirty, err = repo.Dirty(ctx, a.worktree)
		if err == nil && dirty {
			err = fmt.Errorf("capture sync tree not clean")
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e.markTaskGit(ctx, a, a.runID, expected, state, err)
	}
	e.applySyncedCapture(a, note.To, state.Head)
	return nil
}

func (e *Engine) checkStoredTaskGit(ctx context.Context, a *attemptState) error {
	if a.gitChanged {
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	bad, err := e.changedTaskAttempts(ctx, runs)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	if bad[a.task.Attempt] {
		a.gitChanged = true
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	return nil
}

func (e *Engine) checkCaptureSyncState(ctx context.Context, a *attemptState, note captureSyncNote) (gitops.TaskState, error) {
	if a.gitChanged {
		return gitops.TaskState{}, fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	expected := &taskGitState{Path: a.worktree, Branch: a.branch, Head: note.Candidate}
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err == nil && actual.Head == note.Candidate && len(actual.Operations) != 0 && !slices.Equal(actual.Operations, []string{"MERGE_HEAD=" + note.To}) {
		err = fmt.Errorf("capture sync operation does not match intent")
	}
	if err != nil {
		if ctx.Err() != nil {
			return actual, ctx.Err()
		}
		return actual, e.markTaskGit(ctx, a, a.runID, expected, actual, err)
	}
	return actual, nil
}

func (e *Engine) captureAbortState(ctx context.Context, a *attemptState, state *taskGitState, runID int64, candidate, target string) (*taskGitState, error) {
	if state.Head == candidate && slices.Equal(state.Operations, []string{"MERGE_HEAD=" + target}) {
		return state, nil
	}
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return state, err
	}
	sync := readCaptureSync(events)
	intent, err := parseCaptureIntent(events)
	if err != nil {
		return state, err
	}
	if sync == nil || sync.Candidate != candidate || sync.To != target {
		return state, fmt.Errorf("capture sync intent missing or state mismatch")
	}
	if intent == nil {
		intent, err = e.priorCaptureIntent(ctx, a, runID)
		if err != nil {
			return state, err
		}
	}
	if candidate != state.Head {
		if err := e.matchCapturedCommit(ctx, state, candidate, intent); err != nil {
			return state, err
		}
	} else if len(state.Operations) != 0 {
		return state, fmt.Errorf("capture sync candidate has pending operations")
	}
	return &taskGitState{Path: state.Path, Branch: state.Branch, Head: candidate, Operations: []string{"MERGE_HEAD=" + target}}, nil
}

func (e *Engine) priorCaptureIntent(ctx context.Context, a *attemptState, runID int64) (*captureIntent, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return nil, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID >= runID {
			continue
		}
		if run.Stage != "capture" || run.Status != "interrupted" {
			break
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		intent, err := parseCaptureIntent(events)
		if err != nil || intent != nil {
			return intent, err
		}
	}
	return nil, nil
}

func captureAbortNote(events []store.Event, attempt int) (*mergedNext, bool, error) {
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Abort  *sourceAbortNote `json:"task_git_abort"`
			Source *mergedNext      `json:"source_abort"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, false, err
		}
		if note.Abort != nil && note.Abort.Attempt == attempt {
			return note.Source, true, nil
		}
	}
	return nil, false, nil
}

func (e *Engine) checkCaptureAbortRestart(ctx context.Context, a *attemptState, last store.Run) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "capture" || run.Round != last.Round {
			break
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return err
		}
		_, found, err := captureAbortNote(events, a.task.Attempt)
		if err != nil {
			return err
		}
		if found {
			return e.validateCaptureEntry(ctx, a, last)
		}
	}
	return nil
}

func (e *Engine) interruptedCaptureAbort(ctx context.Context, a *attemptState) (bool, error) {
	if a.gitExpected == nil {
		return false, nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID == a.runID {
			continue
		}
		if run.Stage != "capture" || run.Round != a.round || run.Status != "interrupted" {
			break
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return false, err
		}
		source, found, err := captureAbortNote(events, a.task.Attempt)
		if err != nil || !found {
			if err != nil {
				return false, err
			}
			continue
		}
		if source == nil {
			return false, fmt.Errorf("capture abort source missing")
		}
		if err := e.verifyTaskGit(ctx, a, a.gitExpected, run.ID); err != nil {
			return true, err
		}
		a.base, a.candidate = source.Base, source.Candidate
		if len(a.gitExpected.Operations) == 0 {
			a.afterAbort = source
		} else {
			a.conflictTree = &mergedTree{Next: mergedNext{Base: strings.TrimPrefix(a.gitExpected.Operations[0], "MERGE_HEAD="), PreviousBase: a.base, PreviousCandidate: a.candidate}, Round: a.round}
		}
		return true, &agent.RunError{Failure: string(graph.MergeConflict)}
	}
	return false, nil
}

func (e *Engine) cleanCaptureAbort(ctx context.Context, a *attemptState, repo Git, source *treeSource, runs []store.Run) (bool, error) {
	note, err := e.findCaptureAbort(ctx, a, source.attempt, runs)
	if err != nil || note == nil {
		return false, err
	}
	if err := e.verifyCaptureSource(ctx, a, source, runs); err != nil {
		return false, err
	}
	if repo.PendingMerge(ctx, source.path) {
		if err := repo.AbortMerge(ctx, source.path); err != nil {
			return true, err
		}
	}
	if err := e.dropConflictMarkers(ctx, repo, source.path); err != nil {
		return true, err
	}
	source.base, source.commit = note.Base, note.Candidate
	return true, nil
}

func (e *Engine) findCaptureAbort(ctx context.Context, a *attemptState, attempt int, runs []store.Run) (*mergedNext, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID == a.runID || run.Attempt != attempt || run.Stage == "maestro" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if run.Stage == "prepare" && run.Status == "interrupted" {
			recorded, err := prepareTreeRecorded(events)
			if err != nil || recorded {
				return nil, err
			}
			continue
		}
		if run.Stage != "capture" || run.Status != "interrupted" {
			return nil, nil
		}
		note, found, err := captureAbortNote(events, attempt)
		if err != nil {
			return nil, err
		}
		if found {
			if note == nil {
				return nil, fmt.Errorf("capture abort source missing")
			}
			return note, nil
		}
	}
	return nil, nil
}

func prepareTreeRecorded(events []store.Event) (bool, error) {
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return false, err
		}
		for _, key := range []string{"task_git_prepare", "inherit_move", "inherit_move_done", "inherit_sync_intent", "task_git_state", "task_git_abort", "task_git_changed", "source_abort", "head_sync"} {
			if _, ok := note[key]; ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func (e *Engine) verifyCaptureSource(ctx context.Context, a *attemptState, source *treeSource, runs []store.Run) error {
	state, id, _, err := e.taskGitNotes(ctx, runs, source.attempt, 0)
	if err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("capture abort expectation missing")
	}
	state, id, err = e.sourceTransitions(ctx, a, runs, source.attempt, state, id)
	if err != nil {
		return err
	}
	copy := *a
	copy.task.Attempt, copy.worktree, copy.branch, copy.runID = source.attempt, source.path, source.branch, 0
	return e.verifyTaskGit(ctx, &copy, state, id)
}

func mergeCaptureHead(ctx context.Context, repo Git, a *attemptState, head string) ([]string, error) {
	if repo.PendingMerge(ctx, a.worktree) {
		return repo.ConflictFiles(ctx, a.worktree)
	}
	return repo.MergeHead(ctx, a.worktree, head)
}

func (e *Engine) applySyncedCapture(a *attemptState, base, candidate string) {
	a.base, a.candidate = base, candidate
	a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: candidate}
	a.packet.BaseCommit = base
	a.result = map[string]any{"candidate_commit": candidate, "synced": syncedTree{Base: base, Candidate: candidate}}
}

func (e *Engine) sourceAbortState(ctx context.Context, a *attemptState, runs []store.Run, attempt int, state *taskGitState, after int64) (*taskGitState, int64, error) {
	var prior *sourceAbortNote
	for _, run := range runs {
		if run.ID < after || run.Stage == "maestro" {
			continue
		}
		if completedSourceAbort(run, state) {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, after, err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var value struct {
				Abort *sourceAbortNote `json:"task_git_abort"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
				return nil, after, err
			}
			if value.Abort == nil || value.Abort.Attempt != attempt {
				continue
			}
			if sameAbortedState(prior, value.Abort, state) {
				after = run.ID
				continue
			}
			var matched bool
			state, matched, err = e.applySourceAbort(ctx, a, run, attempt, state, value.Abort)
			if err != nil {
				return nil, after, err
			}
			prior = nil
			if matched {
				prior, after = value.Abort, run.ID
			}
		}
	}
	return state, after, nil
}

func sameAbortedState(prior, note *sourceAbortNote, state *taskGitState) bool {
	done := note.Before
	done.Operations = nil
	return prior != nil && sameHeadState(prior.Before, note.Before) && sameHeadState(*state, done)
}

func completedSourceAbort(run store.Run, state *taskGitState) bool {
	var result attemptRunResult
	return json.Unmarshal([]byte(run.Result), &result) == nil && result.AfterAbort != nil && result.AfterAbort.Candidate == state.Head && len(state.Operations) == 0
}

func (e *Engine) applySourceAbort(ctx context.Context, a *attemptState, run store.Run, attempt int, state *taskGitState, note *sourceAbortNote) (*taskGitState, bool, error) {
	if !matchesSourceAbort(note, attempt, state) && run.Stage == "capture" && run.Attempt == attempt {
		before := note.Before
		if len(before.Operations) == 1 && strings.HasPrefix(before.Operations[0], "MERGE_HEAD=") {
			var err error
			state, err = e.captureAbortState(ctx, a, state, run.ID, before.Head, strings.TrimPrefix(before.Operations[0], "MERGE_HEAD="))
			if err != nil {
				return nil, false, e.markAbortError(ctx, a, run.ID, attempt, state, err)
			}
		}
	}
	if !matchesSourceAbort(note, attempt, state) {
		return state, false, nil
	}
	actual, err := e.deps.Git.TaskState(ctx, state.Path, state.Branch)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		copy := *a
		copy.task.Attempt, copy.worktree, copy.branch = attempt, state.Path, state.Branch
		marked := e.markTaskGit(ctx, &copy, run.ID, state, actual, err)
		if attempt == a.task.Attempt {
			a.gitChanged = true
		}
		return nil, false, marked
	}
	if actual.Head == state.Head && len(actual.Operations) == 0 {
		state.Operations = nil
	}
	return state, true, nil
}

func (e *Engine) markAbortError(ctx context.Context, a *attemptState, id int64, attempt int, state *taskGitState, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	copy := *a
	copy.task.Attempt, copy.worktree, copy.branch = attempt, state.Path, state.Branch
	actual, err := e.deps.Git.TaskState(ctx, state.Path, state.Branch)
	if attempt == a.task.Attempt {
		a.gitChanged = true
	}
	return e.markTaskGit(ctx, &copy, id, state, actual, errors.Join(cause, err))
}

func (e *Engine) matchCapturedCommit(ctx context.Context, expected *taskGitState, head string, intent *captureIntent) error {
	if intent == nil || intent.State.Path != expected.Path || intent.State.Branch != expected.Branch || intent.State.Head != expected.Head || !slices.Equal(intent.State.Operations, expected.Operations) {
		return fmt.Errorf("capture intent missing or state mismatch")
	}
	parents := []string{expected.Head}
	for _, operation := range expected.Operations {
		if strings.HasPrefix(operation, "MERGE_HEAD=") {
			parents = append(parents, strings.TrimPrefix(operation, "MERGE_HEAD="))
		}
	}
	actualParents, err := e.deps.Git.CommitParents(ctx, head)
	if err != nil {
		return err
	}
	if !slices.Equal(parents, actualParents) {
		return fmt.Errorf("capture parent mismatch")
	}
	tree, err := e.deps.Git.TaskCommitTree(ctx, head)
	if err != nil {
		return err
	}
	if tree != intent.Tree {
		return fmt.Errorf("capture tree mismatch")
	}
	return nil
}
