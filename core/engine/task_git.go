package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskGitState struct {
	Path       string   `json:"path"`
	Branch     string   `json:"branch"`
	Head       string   `json:"head"`
	Operations []string `json:"operations"`
}

type captureIntent struct {
	State taskGitState `json:"state"`
	Tree  string       `json:"tree"`
}

func (e *Engine) unchangedCapture(ctx context.Context, a *attemptState, empty error) error {
	if a.round >= 2 && a.candidate != "" {
		a.result = map[string]any{"candidate_commit": a.candidate, "unchanged": true}
		return nil
	}
	if a.round != 1 {
		return empty
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	if head == a.base {
		allowed, err := e.unchangedGoalFix(ctx, a)
		if err != nil {
			return err
		}
		if !allowed {
			return empty
		}
	}
	a.candidate = head
	a.result = map[string]any{"candidate_commit": head, "unchanged": true}
	return nil
}

func (e *Engine) recordCaptureIntent(ctx context.Context, a *attemptState) error {
	if a.gitExpected == nil {
		return fmt.Errorf("capture has no task git expectation")
	}
	tree := a.gitSubmitTree
	if tree == "" {
		var err error
		tree, err = e.readSubmitTree(ctx, a)
		if err != nil {
			return err
		}
	}
	if tree == "" {
		return fmt.Errorf("capture has no recorded submit tree")
	}
	return e.writeNote(ctx, a.runID, map[string]any{"task_git_capture": captureIntent{State: *a.gitExpected, Tree: tree}})
}

func (e *Engine) readSubmitTree(ctx context.Context, a *attemptState) (string, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return "", err
	}
	tree := ""
	for _, run := range runs {
		if run.Stage != "implement" || run.Round != a.round {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note struct {
				Tree string `json:"task_git_submit"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return "", err
			}
			if note.Tree != "" {
				tree = note.Tree
			}
		}
	}
	return tree, nil
}

func (e *Engine) validateCaptureEntry(ctx context.Context, a *attemptState, last store.Run) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	state, id, changed, err := e.taskGitNotes(ctx, runs, a.task.Attempt, last.Round)
	if err != nil {
		return err
	}
	if changed {
		a.gitChanged = true
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	if state == nil {
		return e.markTaskGit(ctx, a, last.ID, nil, gitops.TaskState{}, fmt.Errorf("capture expectation missing"))
	}
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e.markTaskGit(ctx, a, id, state, actual, err)
	}
	if actual.Head == state.Head && slices.Equal(actual.Operations, state.Operations) {
		a.gitExpected = state
		return nil
	}
	intent, err := e.readCaptureIntent(ctx, runs, last)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	if err := e.matchCaptureIntent(ctx, a, state, actual, intent); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e.markTaskGit(ctx, a, id, state, actual, err)
	}
	a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: actual.Head}
	return nil
}

func (e *Engine) readCaptureIntent(ctx context.Context, runs []store.Run, last store.Run) (*captureIntent, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID > last.ID {
			continue
		}
		if run.Stage != "capture" || run.Round != last.Round {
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
		if run.Status != "interrupted" {
			break
		}
	}
	return nil, nil
}

func parseCaptureIntent(events []store.Event) (*captureIntent, error) {
	var intent *captureIntent
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Capture *captureIntent `json:"task_git_capture"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, err
		}
		if note.Capture != nil {
			intent = note.Capture
		}
	}
	return intent, nil
}

func (e *Engine) matchCaptureIntent(ctx context.Context, a *attemptState, expected *taskGitState, actual gitops.TaskState, intent *captureIntent) error {
	if intent == nil || intent.State.Head != expected.Head || !slices.Equal(intent.State.Operations, expected.Operations) || len(actual.Operations) != 0 {
		return fmt.Errorf("capture intent missing or state mismatch")
	}
	parents := []string{expected.Head}
	for _, operation := range expected.Operations {
		if strings.HasPrefix(operation, "MERGE_HEAD=") {
			parents = append(parents, strings.TrimPrefix(operation, "MERGE_HEAD="))
		}
	}
	actualParents, err := e.deps.Git.CommitParents(ctx, actual.Head)
	if err != nil {
		return err
	}
	if !slices.Equal(parents, actualParents) {
		return fmt.Errorf("capture parent mismatch")
	}
	dirty, err := e.deps.Git.Dirty(ctx, a.worktree)
	if err != nil {
		return err
	}
	if dirty {
		return fmt.Errorf("captured tree has uncommitted changes")
	}
	tree, _, err := e.deps.Git.SubmitTree(ctx, a.worktree, a.base)
	if err != nil {
		return err
	}
	if tree != intent.Tree {
		return fmt.Errorf("capture tree mismatch")
	}
	return nil
}

func (e *Engine) markSourceChanged(ctx context.Context, a *attemptState, source treeSource, reason string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	note := map[string]any{"task_git_changed": map[string]any{"path": source.path, "branch": source.branch, "attempt": source.attempt, "expected": source.commit, "reason": reason}}
	return e.writeNote(ctx, a.runID, note)
}

func (e *Engine) changedTaskAttempts(ctx context.Context, runs []store.Run) (map[int]bool, error) {
	bad := map[int]bool{}
	for _, run := range runs {
		if run.Stage == "maestro" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note struct {
				Changed *struct {
					Attempt int `json:"attempt"`
				} `json:"task_git_changed"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return nil, err
			}
			if note.Changed != nil {
				attempt := note.Changed.Attempt
				if attempt == 0 {
					attempt = run.Attempt
				}
				bad[attempt] = true
			}
		}
	}
	return bad, nil
}

func (e *Engine) inspectTaskSources(ctx context.Context, a *attemptState, runs []store.Run, bad map[int]bool, heads map[int]string) error {
	for attempt := range attemptNumbers(runs, a.task.Attempt) {
		if bad[attempt] {
			continue
		}
		state, id, _, err := e.taskGitNotes(ctx, runs, attempt, 0)
		if err != nil {
			return err
		}
		if state == nil {
			state, _ = e.recordedSourceState(a, runs, attempt)
			id = 0
		}
		present, err := sourcePathPresent(state.Path)
		if err != nil {
			return err
		}
		if !present {
			exists, err := e.deps.Git.BranchExists(ctx, state.Branch)
			if err != nil {
				return err
			}
			if !exists {
				continue
			}
		}
		state, id, err = e.sourceTransitions(ctx, a, runs, attempt, state, id)
		if err != nil {
			return err
		}
		if id == 0 {
			id = a.runID
		}
		copy := *a
		copy.task.Attempt, copy.worktree, copy.branch, copy.runID = attempt, state.Path, state.Branch, 0
		if err := e.verifyTaskGit(ctx, &copy, state, id); err != nil {
			marked, readErr := e.changedTaskAttempts(ctx, runs)
			if readErr != nil || !marked[attempt] {
				return fmt.Errorf("record changed source: %w", err)
			}
			bad[attempt] = true
			if attempt == a.task.Attempt {
				a.gitChanged = true
				return err
			}
			continue
		}
		heads[attempt] = state.Head
	}
	return nil
}

func validSourceAbort(source *treeSource, next mergedNext, expected *taskGitState, actual gitops.TaskState) bool {
	return expected.Path == source.path && expected.Branch == source.branch && expected.Head == next.PreviousCandidate && actual.Head == expected.Head && slices.Equal(actual.Operations, expected.Operations) && (len(expected.Operations) == 0 || len(expected.Operations) == 1 && expected.Operations[0] == "MERGE_HEAD="+next.Base)
}

func matchesSourceAbort(note *sourceAbortNote, attempt int, state *taskGitState) bool {
	return note != nil && note.Attempt == attempt && note.Before.Path == state.Path && note.Before.Branch == state.Branch && note.Before.Head == state.Head && slices.Equal(note.Before.Operations, state.Operations)
}

func (e *Engine) taskGitNotes(ctx context.Context, runs []store.Run, attempt, round int) (*taskGitState, int64, bool, error) {
	var latest *taskGitState
	var id int64
	changed := false
	for _, run := range runs {
		if run.Attempt != attempt || run.Stage == "maestro" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, 0, false, err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note struct {
				State   *taskGitState `json:"task_git_state"`
				Changed *struct {
					Attempt int `json:"attempt"`
				} `json:"task_git_changed"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return nil, 0, false, err
			}
			if note.Changed != nil && (note.Changed.Attempt == 0 || note.Changed.Attempt == attempt) {
				changed = true
			}
			if note.State != nil && (round == 0 || run.Round == round) {
				latest, id = note.State, run.ID
			}
		}
	}
	return latest, id, changed, nil
}

func (e *Engine) markTaskGit(ctx context.Context, a *attemptState, id int64, expected *taskGitState, actual gitops.TaskState, cause error) error {
	a.gitChanged = true
	if a.runID != 0 {
		id = a.runID
	}
	err := fmt.Errorf("task git state %s: expected %+v, actual %+v: %w", a.worktree, expected, actual, cause)
	if id == 0 {
		return err
	}
	note := map[string]any{"task_git_changed": map[string]any{"path": a.worktree, "branch": a.branch, "attempt": a.task.Attempt, "expected": expected, "actual": actual, "reason": cause.Error()}}
	if writeErr := e.writeNote(context.WithoutCancel(ctx), id, note); writeErr != nil {
		return fmt.Errorf("%v; record task git change: %w", err, writeErr)
	}
	return err
}

func (e *Engine) verifyTaskGit(ctx context.Context, a *attemptState, expected *taskGitState, id int64) error {
	if a.gitChanged {
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err == nil && (expected == nil || expected.Path != a.worktree || expected.Branch != a.branch || expected.Head != actual.Head || !slices.Equal(expected.Operations, actual.Operations)) {
		err = fmt.Errorf("state does not match recorded expectation")
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e.markTaskGit(ctx, a, id, expected, actual, err)
	}
	return nil
}

func taskStateReadError(ctx context.Context, a *attemptState, err error) error {
	if ctx.Err() == nil {
		a.gitChanged = true
	}
	return err
}

func (e *Engine) restartTaskGit(ctx context.Context, a *attemptState, last store.Run) error {
	if err := e.checkStoredTaskGit(ctx, a); err != nil {
		return err
	}
	if last.Stage != "implement" {
		return nil
	}
	if err := e.checkPriorTaskGit(ctx, a); err != nil {
		return err
	}
	tree, err := e.readSubmitTree(ctx, a)
	a.gitSubmitTree = tree
	return err
}

func (e *Engine) checkPriorTaskGit(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	state, id, changed, err := e.taskGitNotes(ctx, runs, a.task.Attempt, a.round)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	if changed {
		a.gitChanged = true
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	if a.gitExpected != nil {
		state = a.gitExpected
	}
	if state != nil {
		state, id, err = e.sourceAbortState(ctx, a, runs, a.task.Attempt, state, id)
		if err != nil {
			return err
		}
		previous := *state
		state, err = e.acceptHeadIntent(ctx, a, runs, state, id)
		if err != nil {
			return err
		}
		if err := e.verifyTaskGit(ctx, a, state, id); err != nil {
			return err
		}
		if !sameHeadState(previous, *state) {
			if err := e.writeNote(ctx, runs[len(runs)-1].ID, map[string]any{"task_git_state": state}); err != nil {
				return err
			}
		}
		a.gitExpected = state
	}
	return nil
}

func (e *Engine) beginTaskGit(ctx context.Context, a *attemptState) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	state, id, changed, err := e.taskGitNotes(ctx, runs, a.task.Attempt, a.round)
	if err != nil {
		return taskStateReadError(ctx, a, err)
	}
	if changed {
		a.gitChanged = true
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	if a.gitExpected != nil {
		state = a.gitExpected
	}
	if state == nil {
		state, err = e.initialTaskGit(ctx, a, runs)
		if err != nil {
			return err
		}
		if len(runs) > 0 {
			id = runs[len(runs)-1].ID
		}
	}
	state, err = e.acceptHeadIntent(ctx, a, runs, state, id)
	if err != nil {
		return err
	}
	if err := e.verifyTaskGit(ctx, a, state, id); err != nil {
		return err
	}
	a.gitExpected = state
	return nil
}

func (e *Engine) initialTaskGit(ctx context.Context, a *attemptState, runs []store.Run) (*taskGitState, error) {
	head, _ := recordedCommit(runs, a.task.Attempt, a.runID)
	if a.candidate != "" {
		head = a.candidate
	}
	if a.mergedTree != nil && a.round == a.mergedTree.Round+1 {
		head = a.mergedTree.PreviousCandidate
		actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
		if err != nil {
			return nil, e.markTaskGit(ctx, a, 0, nil, actual, err)
		}
		if actual.Head == a.mergedTree.Next.Candidate && len(actual.Operations) == 0 {
			head = a.mergedTree.Next.Candidate
		}
	}
	state := &taskGitState{Path: a.worktree, Branch: a.branch, Head: head}
	if a.conflictTree == nil || a.round != a.conflictTree.Round+1 {
		return state, nil
	}
	state.Head = a.conflictTree.Next.PreviousCandidate
	moved, err := e.pendingConflictMove(ctx, a, runs, state)
	if err != nil || moved {
		return state, err
	}
	return state, e.conflictTaskOperations(ctx, a, runs, state)
}

func (e *Engine) conflictTaskOperations(ctx context.Context, a *attemptState, runs []store.Run, state *taskGitState) error {
	for _, run := range runs {
		if run.Round == a.conflictTree.Round && run.Stage == "capture" && conflictContinue(run) != nil && a.conflictTree.Next.Kind == "conflict" {
			state.Operations = []string{"MERGE_HEAD=" + a.conflictTree.Next.Base}
		}
	}
	if a.conflictTree.Next.Kind == "conflict_unresolved" {
		previous, _, _, err := e.taskGitNotes(ctx, runs, a.task.Attempt, a.conflictTree.Round)
		if err != nil {
			return err
		}
		if previous != nil {
			state.Operations = previous.Operations
		}
	}
	return nil
}

func (e *Engine) pendingConflictMove(ctx context.Context, a *attemptState, runs []store.Run, state *taskGitState) (bool, error) {
	for _, run := range runs {
		if run.Round != a.round || run.Stage != "implement" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return false, err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note struct {
				Move *struct{ Head, Target string } `json:"task_git_move"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return false, err
			}
			if note.Move == nil || note.Move.Head != state.Head || note.Move.Target != a.conflictTree.Next.Base {
				continue
			}
			return e.checkConflictMove(ctx, a, state, run.ID, note.Move.Target)
		}
	}
	return false, nil
}

func (e *Engine) checkConflictMove(ctx context.Context, a *attemptState, state *taskGitState, id int64, target string) (bool, error) {
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, e.markTaskGit(ctx, a, id, state, actual, err)
	}
	if actual.Head == state.Head && len(actual.Operations) == 0 {
		return true, nil
	}
	if actual.Head == state.Head && slices.Equal(actual.Operations, []string{"MERGE_HEAD=" + target}) {
		state.Operations = actual.Operations
		return true, nil
	}
	parents, err := e.deps.Git.CommitParents(ctx, actual.Head)
	if err == nil && len(actual.Operations) == 0 && slices.Equal(parents, []string{state.Head, target}) {
		state.Head = actual.Head
		return true, nil
	}
	return false, e.markTaskGit(ctx, a, id, state, actual, fmt.Errorf("conflict move does not match recorded intent"))
}

func (e *Engine) openTaskGit(ctx context.Context, a *attemptState) error {
	a.gitSubmitTree = ""
	if err := e.beginTaskGit(ctx, a); err != nil {
		return err
	}
	if err := e.moveConflictTree(ctx, a); err != nil {
		return err
	}
	if a.capturedHead == "" {
		if err := e.moveMergedTree(ctx, a); err != nil {
			return err
		}
	}
	return e.recordTaskGit(ctx, a)
}

func (e *Engine) recordTaskGit(ctx context.Context, a *attemptState) error {
	if a.gitChanged {
		return fmt.Errorf("task git state previously changed: %s", a.worktree)
	}
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return e.markTaskGit(ctx, a, a.runID, a.gitExpected, actual, err)
	}
	state := &taskGitState{Path: a.worktree, Branch: a.branch, Head: actual.Head, Operations: actual.Operations}
	if err := e.writeNote(ctx, a.runID, map[string]any{"task_git_state": state}); err != nil {
		return fmt.Errorf("record task git state: %w", err)
	}
	a.gitExpected = state
	return nil
}
