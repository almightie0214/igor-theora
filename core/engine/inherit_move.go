package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"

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
			if id, ok := doneJournal(event.Payload); ok {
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

func doneJournal(payload string) (int64, bool) {
	var wrap struct {
		Done *struct {
			JournalRun int64  `json:"journal_run"`
			Outcome    string `json:"outcome"`
		} `json:"inherit_move_done"`
	}
	if json.Unmarshal([]byte(payload), &wrap) != nil || wrap.Done == nil || wrap.Done.JournalRun == 0 {
		return 0, false
	}
	return wrap.Done.JournalRun, true
}

func (e *Engine) startMove(ctx context.Context, a *attemptState, source treeSource) (moveNote, error) {
	_, branch := e.taskTree(a.task, a.task.Attempt)
	note := moveNote{
		From: source.attempt, To: a.task.Attempt,
		FromBranch: source.branch, ToBranch: branch,
		Commit: source.commit, Base: source.base, JournalRun: a.runID,
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"inherit_move": note}); err != nil {
		return moveNote{}, err
	}
	return note, nil
}

func (e *Engine) completeMove(ctx context.Context, a *attemptState, repo *gitops.Repo, runs []store.Run, note moveNote) (bool, error) {
	merged, oldBase, err := e.finishMoveSteps(ctx, a, repo, note)
	if err != nil {
		if skip, ok := err.(inheritSkip); ok {
			e.warnInherit(a, skip.reason)
			if dropErr := e.abandonMove(ctx, a, repo, note); dropErr != nil {
				return false, dropErr
			}
			if doneErr := e.writeMoveDone(ctx, a, note.JournalRun, "abandoned"); doneErr != nil {
				return false, doneErr
			}
			return false, nil
		}
		return false, err
	}
	if err := e.writeMoveDone(ctx, a, note.JournalRun, "inherited"); err != nil {
		return false, err
	}
	return e.finishAdopt(ctx, a, repo, runs, note.From, note.Base, merged, oldBase)
}

func (e *Engine) finishMoveSteps(ctx context.Context, a *attemptState, repo *gitops.Repo, note moveNote) (bool, string, error) {
	fromPath, _ := e.taskTree(a.task, note.From)
	toPath, _ := e.taskTree(a.task, note.To)
	if err := journalReady(ctx, repo, note, fromPath, toPath); err != nil {
		return false, "", err
	}
	branchDone, pathDone, err := moveProgress(ctx, repo, fromPath, toPath, note.FromBranch, note.ToBranch)
	if err != nil {
		return false, "", err
	}
	if err := e.carryLocated(ctx, repo, a, note, fromPath, toPath, pathDone); err != nil {
		return false, "", err
	}
	if !branchDone {
		if err := repo.RenameBranch(ctx, note.FromBranch, note.ToBranch); err != nil {
			return false, "", err
		}
	}
	if !pathDone {
		if err := repo.MoveWorktree(ctx, fromPath, toPath); err != nil {
			return false, "", err
		}
	}
	if err := e.swapOwner(repo, fromPath, toPath, note.ToBranch); err != nil {
		return false, "", err
	}
	if err := moveOutputs(e.attemptOutputs(a.task, note.From), e.attemptOutputs(a.task, note.To)); err != nil {
		return false, "", err
	}
	return e.mergeIfMoved(ctx, repo, toPath, note.Base)
}

func moveProgress(ctx context.Context, repo *gitops.Repo, fromPath, toPath, fromBranch, toBranch string) (bool, bool, error) {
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

func pathRegistered(ctx context.Context, repo *gitops.Repo, path string) (bool, error) {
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

func journalReady(ctx context.Context, repo *gitops.Repo, note moveNote, fromPath, toPath string) error {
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
	if note.Commit == "" {
		return inheritSkip{"recorded commit missing"}
	}
	head, err := repo.WorktreeHead(ctx, path)
	if err != nil {
		return inheritSkip{"worktree head unreadable"}
	}
	ancestor, err := repo.IsAncestor(ctx, note.Commit, head)
	if err != nil || !ancestor {
		return inheritSkip{"recorded commit is not an ancestor of HEAD"}
	}
	return nil
}

func (e *Engine) carryLocated(ctx context.Context, repo *gitops.Repo, a *attemptState, note moveNote, fromPath, toPath string, pathDone bool) error {
	path := fromPath
	if pathDone {
		path = toPath
	}
	return carryDirty(ctx, repo, path, a.task.GoalID, a.task.ID, note.From)
}

func carryDirty(ctx context.Context, repo *gitops.Repo, path, goal, task string, attempt int) error {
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

func (e *Engine) swapOwner(repo *gitops.Repo, fromPath, toPath, branch string) error {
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

func (e *Engine) mergeIfMoved(ctx context.Context, repo *gitops.Repo, worktree, recordedBase string) (bool, string, error) {
	head, err := repo.Head(ctx)
	if err != nil {
		return false, "", err
	}
	if recordedBase == "" || head == recordedBase {
		return false, recordedBase, nil
	}
	if err := repo.MergeHead(ctx, worktree, head); err != nil {
		var conflict *gitops.ErrMergeConflict
		if errors.As(err, &conflict) {
			return false, recordedBase, inheritSkip{"merge conflict"}
		}
		return false, recordedBase, err
	}
	return true, recordedBase, nil
}

func (e *Engine) abandonMove(ctx context.Context, a *attemptState, repo *gitops.Repo, note moveNote) error {
	for _, attempt := range []int{note.From, note.To} {
		path := treePathOf(e, a, attempt)
		if path == "" {
			continue
		}
		if err := dropJournalPath(ctx, repo, path, note); err != nil {
			return err
		}
	}
	for _, branch := range []string{note.FromBranch, note.ToBranch} {
		if branch == "" {
			continue
		}
		if err := repo.DeleteTaskBranch(ctx, branch); err != nil {
			return err
		}
	}
	return nil
}

func dropJournalPath(ctx context.Context, repo *gitops.Repo, path string, note moveNote) error {
	branch, ok, err := repo.RegisteredBranch(ctx, path)
	if err != nil {
		return err
	}
	if ok && (branch == note.FromBranch || branch == note.ToBranch) {
		return repo.RemoveRegistered(ctx, path)
	}
	return repo.RemoveOwner(path)
}

func treePathOf(e *Engine, a *attemptState, attempt int) string {
	if attempt < 1 {
		return ""
	}
	path, _ := e.taskTree(a.task, attempt)
	return path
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
