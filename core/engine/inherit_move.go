package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) openMove(ctx context.Context, a *attemptState, runs []store.Run) (*moveNote, []int64, error) {
	closed := map[int64]bool{}
	var open []moveNote
	for _, run := range runs {
		if run.Attempt != a.task.Attempt || run.Stage != "prepare" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			if id, ok := doneJournal(event.Payload, run.Result); ok {
				closed[id] = true
			}
			note, ok := parseMove(event.Payload)
			if ok && run.ID != a.runID {
				open = append(open, note)
			}
		}
	}
	var pending []moveNote
	for _, note := range open {
		if !closed[note.JournalRun] {
			pending = append(pending, note)
		}
	}
	if len(pending) == 0 {
		return nil, nil, nil
	}
	best := pending[0]
	var skipped []int64
	for _, note := range pending[1:] {
		if note.JournalRun > best.JournalRun {
			skipped = append(skipped, best.JournalRun)
			best = note
			continue
		}
		skipped = append(skipped, note.JournalRun)
	}
	return &best, skipped, nil
}

func parseMove(payload string) (moveNote, bool) {
	var wrap struct {
		Move *moveNote `json:"inherit_move"`
	}
	if json.Unmarshal([]byte(payload), &wrap) != nil || wrap.Move == nil || wrap.Move.JournalRun == 0 {
		return moveNote{}, false
	}
	return *wrap.Move, true
}

func doneJournal(payload, result string) (int64, bool) {
	var wrap struct {
		Done *struct {
			JournalRun int64  `json:"journal_run"`
			Outcome    string `json:"outcome"`
		} `json:"inherit_move_done"`
	}
	if json.Unmarshal([]byte(payload), &wrap) != nil || wrap.Done == nil || wrap.Done.JournalRun == 0 {
		return 0, false
	}
	if wrap.Done.Outcome == "inherited" {
		// The note precedes FinishRun; until the adopted HEAD and base are durable, the journal is still needed to finish a stopped prepare.
		var adopted struct {
			Base      string `json:"base_commit"`
			Inherited struct {
				Head string `json:"head"`
			} `json:"inherited"`
		}
		if json.Unmarshal([]byte(result), &adopted) != nil || adopted.Base == "" || adopted.Inherited.Head == "" {
			return 0, false
		}
	}
	return wrap.Done.JournalRun, true
}

func (e *Engine) sourceReady(ctx context.Context, repo Git, source treeSource) string {
	if source.commit == "" {
		return "recorded commit missing"
	}
	head, err := repo.WorktreeHead(ctx, source.path)
	if err != nil {
		return "worktree head unreadable"
	}
	if head != source.commit {
		return fmt.Sprintf("HEAD expected %s, actual %s", source.commit, head)
	}
	dirty, err := repo.Dirty(ctx, source.path)
	if err != nil {
		return "worktree status unreadable"
	}
	if !dirty && head == source.base {
		return "nothing to keep"
	}
	return ""
}

func (e *Engine) startMove(ctx context.Context, a *attemptState, source treeSource) (moveNote, error) {
	state, err := e.deps.Git.TaskState(ctx, source.path, source.branch)
	if err == nil && (state.Head != source.commit || len(state.Operations) != 0) {
		err = fmt.Errorf("source %s: expected HEAD %s without operation, actual %+v", source.path, source.commit, state)
	}
	if err != nil {
		if ctx.Err() != nil {
			return moveNote{}, err
		}
		markErr := e.markMoveChanged(ctx, a, moveNote{From: source.attempt, To: a.task.Attempt}, err)
		return moveNote{}, errors.Join(err, markErr)
	}
	tree, _, err := e.deps.Git.SubmitTree(ctx, source.path, source.commit)
	if err != nil {
		if ctx.Err() != nil {
			return moveNote{}, err
		}
		markErr := e.markMoveChanged(ctx, a, moveNote{From: source.attempt, To: a.task.Attempt}, err)
		return moveNote{}, errors.Join(err, markErr)
	}
	_, branch := e.taskTree(a.task, a.task.Attempt)
	note := moveNote{
		From: source.attempt, To: a.task.Attempt,
		FromBranch: source.branch, ToBranch: branch,
		Commit: source.commit, Tree: tree, Operations: state.Operations, Base: source.base, JournalRun: a.runID,
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"inherit_move": note}); err != nil {
		return moveNote{}, err
	}
	return note, nil
}

func (e *Engine) completeMove(ctx context.Context, a *attemptState, repo Git, runs []store.Run, note moveNote) (bool, error) {
	bad, err := e.changedTaskAttempts(ctx, runs)
	if err != nil {
		return false, err
	}
	if bad[note.From] || bad[note.To] {
		a.gitChanged = true
		return false, errors.New("interrupted move contains a changed task tree")
	}
	headNote, err := e.finishMoveSteps(ctx, a, repo, note)
	if err != nil {
		if ctx.Err() == nil {
			if markErr := e.markMoveChanged(ctx, a, note, err); markErr != nil {
				return false, errors.Join(err, markErr)
			}
		}
		return false, err
	}
	if err := e.writeMoveDone(ctx, a, note.JournalRun, "inherited"); err != nil {
		return false, err
	}
	return e.finishAdopt(ctx, a, repo, runs, note.From, headNote)
}

func (e *Engine) finishMoveSteps(ctx context.Context, a *attemptState, repo Git, note moveNote) (*headSyncNote, error) {
	fromPath, _ := e.taskTree(a.task, note.From)
	toPath, _ := e.taskTree(a.task, note.To)
	if err := e.journalReady(ctx, a, repo, note, fromPath, toPath); err != nil {
		return nil, err
	}
	branchDone, pathDone, err := moveProgress(ctx, repo, fromPath, toPath, note.FromBranch, note.ToBranch)
	if err != nil {
		return nil, err
	}
	if err := e.carryLocated(ctx, repo, a, note, fromPath, toPath, pathDone); err != nil {
		return nil, err
	}
	if !branchDone {
		if err := repo.RenameBranch(ctx, note.FromBranch, note.ToBranch); err != nil {
			return nil, err
		}
	}
	if !pathDone {
		if err := repo.MoveWorktree(ctx, fromPath, toPath); err != nil {
			return nil, err
		}
	}
	if err := e.swapOwner(repo, fromPath, toPath, note.ToBranch); err != nil {
		return nil, err
	}
	if err := moveOutputs(e.attemptOutputs(a.task, note.From), e.attemptOutputs(a.task, note.To)); err != nil {
		return nil, err
	}
	headNote, err := e.mergeIfMoved(ctx, repo, a, toPath, note.Base, note.JournalRun)
	if err != nil {
		return nil, err
	}
	if err := e.checkMoveState(ctx, a, repo, note, toPath, note.ToBranch, true); err != nil {
		return nil, err
	}
	state, err := repo.TaskState(ctx, toPath, note.ToBranch)
	if err != nil {
		return nil, err
	}
	a.gitExpected = &taskGitState{Path: toPath, Branch: note.ToBranch, Head: state.Head, Operations: state.Operations}
	return headNote, nil
}

func moveProgress(ctx context.Context, repo Git, fromPath, toPath, fromBranch, toBranch string) (bool, bool, error) {
	fromOn, err := repo.BranchExists(ctx, fromBranch)
	if err != nil {
		return false, false, err
	}
	toOn, err := repo.BranchExists(ctx, toBranch)
	if err != nil {
		return false, false, err
	}
	branchDone, ok := judgePair(fromOn, toOn)
	if !ok {
		return false, false, inheritSkip{"cannot judge branch"}
	}
	fromRegistered, err := pathRegistered(ctx, repo, fromPath)
	if err != nil {
		return false, false, err
	}
	toRegistered, err := pathRegistered(ctx, repo, toPath)
	if err != nil {
		return false, false, err
	}
	pathDone, ok := judgePair(fromRegistered, toRegistered)
	if !ok {
		return false, false, inheritSkip{"cannot judge worktree"}
	}
	return branchDone, pathDone, nil
}

func pathRegistered(ctx context.Context, repo Git, path string) (bool, error) {
	branch, ok, err := repo.RegisteredBranch(ctx, path)
	if err != nil {
		return false, err
	}
	return ok && branch != "", nil
}

func judgePair(from, to bool) (done, ok bool) {
	switch {
	case from && !to:
		return false, true
	case to && !from:
		return true, true
	default:
		return false, false
	}
}

func (e *Engine) journalReady(ctx context.Context, a *attemptState, repo Git, note moveNote, fromPath, toPath string) error {
	branchDone, pathDone, err := moveProgress(ctx, repo, fromPath, toPath, note.FromBranch, note.ToBranch)
	if err != nil {
		return err
	}
	path, branch := fromPath, note.FromBranch
	if pathDone {
		path = toPath
	}
	if branchDone {
		branch = note.ToBranch
	}
	registered, ok, err := repo.RegisteredBranch(ctx, path)
	if err != nil {
		return err
	}
	if !ok || registered != branch {
		return inheritSkip{"worktree registration does not match journal"}
	}
	if err := journalOwner(ctx, repo, note, fromPath, toPath, pathDone, branchDone); err != nil {
		return err
	}
	return e.checkMoveState(ctx, a, repo, note, path, branch, branchDone || pathDone)
}

func (e *Engine) markMoveChanged(ctx context.Context, a *attemptState, note moveNote, cause error) error {
	a.gitChanged = true
	for _, attempt := range []int{note.From, note.To} {
		path, branch := e.taskTree(a.task, attempt)
		payload := map[string]any{"task_git_changed": map[string]any{"path": path, "branch": branch, "attempt": attempt, "reason": cause.Error()}}
		if err := e.writeNote(context.WithoutCancel(ctx), a.runID, payload); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) checkMoveState(ctx context.Context, a *attemptState, repo Git, note moveNote, path, branch string, moved bool) error {
	if note.Commit == "" || note.Tree == "" {
		return inheritSkip{"move expectation missing"}
	}
	state, err := e.readMoveState(ctx, a, repo, note, path, branch, moved)
	if err != nil {
		return err
	}
	if !slices.Equal(state.Operations, note.Operations) {
		return fmt.Errorf("move %s operations: expected %v, actual %v", path, note.Operations, state.Operations)
	}
	if state.Head == note.Commit && !moved {
		tree, _, err := repo.SubmitTree(ctx, path, note.Commit)
		if err != nil {
			return err
		}
		if tree != note.Tree {
			return fmt.Errorf("move %s tree: expected %s, actual %s", path, note.Tree, tree)
		}
		return nil
	}
	if moved {
		selected, err := e.checkMoveSync(ctx, a, repo, note, path, state.Head)
		if err != nil || selected {
			return err
		}
	}
	return checkCarriedMove(ctx, repo, note, path, state.Head)
}

func (e *Engine) readMoveState(ctx context.Context, a *attemptState, repo Git, note moveNote, path, branch string, moved bool) (gitops.TaskState, error) {
	state, err := repo.TaskMoveState(ctx, path, branch)
	if err != nil || !moved || slices.Equal(state.Operations, note.Operations) {
		return state, err
	}
	if err := e.abortMoveSync(ctx, a, repo, note, path, state); err != nil {
		return state, err
	}
	return repo.TaskMoveState(ctx, path, branch)
}

func (e *Engine) abortMoveSync(ctx context.Context, a *attemptState, repo Git, note moveNote, path string, state gitops.TaskState) error {
	if len(note.Operations) != 0 || len(state.Operations) != 1 || !strings.HasPrefix(state.Operations[0], "MERGE_HEAD=") {
		return fmt.Errorf("move %s unexpected operations: %v", path, state.Operations)
	}
	target := strings.TrimPrefix(state.Operations[0], "MERGE_HEAD=")
	intents, err := e.moveSyncIntents(ctx, a, note.JournalRun)
	if err != nil {
		return err
	}
	for i, intent := range intents {
		if intent.Head != state.Head || intent.Target != target {
			continue
		}
		synced, err := moveSyncChain(ctx, repo, note, path, state.Head, intents[:i])
		if err != nil {
			return err
		}
		if !synced {
			if err := checkMoveCommit(ctx, repo, note, path, state.Head); err != nil {
				return err
			}
		}
		return repo.AbortMerge(ctx, path)
	}
	return fmt.Errorf("move %s unexpected operations: %v", path, state.Operations)
}

type moveSyncIntent struct {
	Journal int64  `json:"journal_run"`
	Head    string `json:"head"`
	Target  string `json:"target"`
	Clean   bool   `json:"clean"`
}

func (e *Engine) moveSyncIntents(ctx context.Context, a *attemptState, journal int64) ([]moveSyncIntent, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, err
	}
	var intents []moveSyncIntent
	for _, run := range runs {
		if run.Stage != "prepare" || run.ID < journal {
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
			var value struct {
				Sync *moveSyncIntent `json:"inherit_sync_intent"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
				return nil, err
			}
			if value.Sync != nil && value.Sync.Journal == journal && value.Sync.Clean {
				intents = append(intents, *value.Sync)
			}
		}
	}
	return intents, nil
}

// Walk recorded intents backwards so every merge is justified in execution order.
func moveSyncChain(ctx context.Context, repo Git, note moveNote, path, head string, intents []moveSyncIntent) (bool, error) {
	matched := false
	for i := len(intents) - 1; i >= 0 && head != note.Commit; i-- {
		parents, err := repo.CommitParents(ctx, head)
		if err != nil {
			return false, err
		}
		if len(parents) == 2 && parents[0] == intents[i].Head && parents[1] == intents[i].Target {
			head, matched = parents[0], true
		}
	}
	if !matched {
		return false, nil
	}
	return true, checkMoveCommit(ctx, repo, note, path, head)
}

func (e *Engine) checkMoveSync(ctx context.Context, a *attemptState, repo Git, note moveNote, path, head string) (bool, error) {
	intents, err := e.moveSyncIntents(ctx, a, note.JournalRun)
	if err != nil {
		return false, err
	}
	matched, err := moveSyncChain(ctx, repo, note, path, head, intents)
	if err != nil || !matched {
		return matched, err
	}
	dirty, err := repo.Dirty(ctx, path)
	if err != nil {
		return true, err
	}
	if dirty {
		return true, fmt.Errorf("move %s tree is dirty", path)
	}
	return true, nil
}

func checkMoveCommit(ctx context.Context, repo Git, note moveNote, path, head string) error {
	if head != note.Commit {
		parents, err := repo.CommitParents(ctx, head)
		if err != nil {
			return err
		}
		if !slices.Equal(parents, []string{note.Commit}) {
			return fmt.Errorf("move %s HEAD: expected parent %s, actual %s with parents %v", path, note.Commit, head, parents)
		}
	}
	tree, err := repo.TaskCommitTree(ctx, head)
	if err != nil {
		return err
	}
	if tree != note.Tree {
		return fmt.Errorf("move %s tree: expected %s, actual %s", path, note.Tree, tree)
	}
	return nil
}

func checkCarriedMove(ctx context.Context, repo Git, note moveNote, path, head string) error {
	if err := checkMoveCommit(ctx, repo, note, path, head); err != nil {
		return err
	}
	dirty, err := repo.Dirty(ctx, path)
	if err != nil {
		return err
	}
	if dirty {
		return fmt.Errorf("move %s tree is dirty", path)
	}
	return nil
}

func (e *Engine) carryLocated(ctx context.Context, repo Git, a *attemptState, note moveNote, fromPath, toPath string, pathDone bool) error {
	path := fromPath
	if pathDone {
		path = toPath
	}
	head, err := repo.WorktreeHead(ctx, path)
	if err != nil || head != note.Commit || pathDone {
		return err
	}
	return carryDirty(ctx, repo, path, a.task.GoalID, a.task.ID, note.From)
}

func carryDirty(ctx context.Context, repo Git, path, goal, task string, attempt int) error {
	dirty, err := repo.Dirty(ctx, path)
	if err != nil || !dirty {
		return err
	}
	_, err = repo.Carry(ctx, path, goal, task, attempt)
	if errors.Is(err, gitops.ErrNothingToCommit) {
		return nil
	}
	return err
}

func (e *Engine) swapOwner(repo Git, fromPath, toPath, branch string) error {
	if err := repo.WriteOwner(toPath, branch); err != nil {
		return err
	}
	if fromPath == toPath {
		return nil
	}
	return repo.RemoveOwner(fromPath)
}

func moveOutputs(from, to string) error {
	_, fromErr := os.Lstat(from)
	_, toErr := os.Lstat(to)
	switch {
	case fromErr == nil && toErr == nil:
		return os.RemoveAll(from)
	case fromErr == nil:
		return os.Rename(from, to)
	default:
		return nil
	}
}

func (e *Engine) mergeIfMoved(ctx context.Context, repo Git, a *attemptState, worktree, recordedBase string, journal ...int64) (*headSyncNote, error) {
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return nil, err
	}
	if len(journal) != 0 && head != recordedBase {
		before, err := repo.WorktreeHead(ctx, worktree)
		if err != nil {
			return nil, err
		}
		dirty, err := repo.Dirty(ctx, worktree)
		if err != nil {
			return nil, err
		}
		intent := map[string]any{"journal_run": journal[0], "head": before, "target": head, "clean": !dirty && !repo.PendingMerge(ctx, worktree)}
		if err := e.writeNote(ctx, a.runID, map[string]any{"inherit_sync_intent": intent}); err != nil {
			return nil, err
		}
	}
	note, err := e.inspectHead(ctx, repo, head, worktree, recordedBase)
	if err != nil {
		return nil, err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"head_sync": note}); err != nil {
		return nil, err
	}
	return note, nil
}

// Requires an ownership marker for this move.
// Rename leaves the source marker naming the old branch; a move leaves that marker beside the old path until the destination marker is written.
func journalOwner(ctx context.Context, repo Git, note moveNote, fromPath, toPath string, pathDone, branchDone bool) error {
	path := fromPath
	if pathDone {
		path = toPath
	}
	_, owner, err := repo.Registration(ctx, path)
	if err != nil {
		return err
	}
	if ownerAcceptable(owner, note, pathDone, branchDone) {
		return nil
	}
	if pathDone && strings.TrimSpace(owner) == "" {
		_, previous, err := repo.Registration(ctx, fromPath)
		if err != nil {
			return err
		}
		if previous == note.FromBranch {
			return nil
		}
	}
	return inheritSkip{"worktree ownership does not match journal"}
}

func ownerAcceptable(owner string, note moveNote, pathDone, branchDone bool) bool {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return false
	}
	if !pathDone && !branchDone {
		return owner == note.FromBranch
	}
	if pathDone {
		return owner == note.ToBranch
	}
	return owner == note.FromBranch || owner == note.ToBranch
}

func (e *Engine) writeNote(ctx context.Context, runID int64, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return e.deps.Store.AppendEvent(ctx, runID, "note", string(data), e.deps.Clock.Now())
}

func (e *Engine) writeMoveDone(ctx context.Context, a *attemptState, journal int64, outcome string) error {
	return e.writeNote(ctx, a.runID, map[string]any{"inherit_move_done": map[string]any{"journal_run": journal, "outcome": outcome}})
}

func (e *Engine) closeJournals(ctx context.Context, a *attemptState, journals []int64, outcome string) error {
	for _, journal := range journals {
		if err := e.writeMoveDone(ctx, a, journal, outcome); err != nil {
			return err
		}
	}
	return nil
}
