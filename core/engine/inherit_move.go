package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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
		// The note precedes FinishRun. Until the adopted HEAD and base are
		// durable, the journal is still needed to finish a stopped prepare.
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

func (e *Engine) completeMove(ctx context.Context, a *attemptState, repo Git, runs []store.Run, note moveNote) (bool, error) {
	merged, incorporated, err := e.finishMoveSteps(ctx, a, repo, note)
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
	return e.finishAdopt(ctx, a, repo, runs, note.From, note.Base, merged, incorporated)
}

func (e *Engine) finishMoveSteps(ctx context.Context, a *attemptState, repo Git, note moveNote) (bool, string, error) {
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
	return e.mergeIfMoved(ctx, repo, a, toPath, note.Base)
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

func journalReady(ctx context.Context, repo Git, note moveNote, fromPath, toPath string) error {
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

func (e *Engine) carryLocated(ctx context.Context, repo Git, a *attemptState, note moveNote, fromPath, toPath string, pathDone bool) error {
	path := fromPath
	if pathDone {
		path = toPath
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return err
	}
	source := treeSource{attempt: note.From, path: path, branch: note.FromBranch}
	if err := e.cleanSourceConflict(ctx, a, repo, &source, runs); err != nil {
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

func (e *Engine) mergeIfMoved(ctx context.Context, repo Git, a *attemptState, worktree, recordedBase string) (bool, string, error) {
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return false, "", err
	}
	note, err := e.inspectHead(ctx, repo, head, worktree, recordedBase)
	if err != nil {
		return false, "", err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"head_sync": note}); err != nil {
		return false, "", err
	}
	if note.Outcome == "merged" {
		return true, note.To, nil
	}
	return false, recordedBase, nil
}

// journalOwner requires an ownership marker that belongs to this move.
// Rename leaves the source marker naming the old branch. A move leaves that
// marker beside the old path until the destination marker is written.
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

func (e *Engine) abandonMove(ctx context.Context, a *attemptState, repo Git, note moveNote) error {
	fromPath, toPath := treePathOf(e, a, note.From), treePathOf(e, a, note.To)
	for _, path := range []string{fromPath, toPath} {
		if path == "" {
			continue
		}
		if err := dropJournalPath(ctx, repo, path, note, fromPath, toPath); err != nil {
			return err
		}
	}
	// Keep both markers until every registered checkout has been judged and removed.
	// A moved checkout may still be owned only by the marker beside the old path.
	for _, path := range []string{fromPath, toPath} {
		if path != "" {
			if err := repo.RemoveOwner(path); err != nil {
				return err
			}
		}
	}
	return deleteFreeBranches(ctx, repo, note, fromPath, toPath)
}

func deleteFreeBranches(ctx context.Context, repo Git, note moveNote, fromPath, toPath string) error {
	for _, branch := range []string{note.FromBranch, note.ToBranch} {
		if branch == "" {
			continue
		}
		checked, err := branchCheckedOut(ctx, repo, branch, fromPath, toPath)
		if err != nil {
			return err
		}
		if checked {
			continue
		}
		if err := repo.DeleteTaskBranch(ctx, branch); err != nil {
			return err
		}
	}
	return nil
}

func branchCheckedOut(ctx context.Context, repo Git, branch, fromPath, toPath string) (bool, error) {
	for _, path := range []string{fromPath, toPath} {
		if path == "" {
			continue
		}
		registered, ok, err := repo.RegisteredBranch(ctx, path)
		if err != nil {
			return false, err
		}
		if ok && registered == branch {
			return true, nil
		}
	}
	return false, nil
}

func dropJournalPath(ctx context.Context, repo Git, path string, note moveNote, fromPath, toPath string) error {
	branch, ok, err := repo.RegisteredBranch(ctx, path)
	if err != nil {
		return err
	}
	if !ok || (branch != note.FromBranch && branch != note.ToBranch) {
		return nil
	}
	owned, err := journalOwned(ctx, repo, note, path, fromPath, toPath)
	if err != nil || !owned {
		return err
	}
	return repo.RemoveRegistered(ctx, path)
}

func journalOwned(ctx context.Context, repo Git, note moveNote, path, fromPath, toPath string) (bool, error) {
	_, owner, err := repo.Registration(ctx, path)
	if err != nil {
		return false, err
	}
	if ownedByJournal(owner, note) {
		return true, nil
	}
	if strings.TrimSpace(owner) != "" {
		return false, nil
	}
	other := toPath
	if path == toPath {
		other = fromPath
	}
	_, previous, err := repo.Registration(ctx, other)
	if err != nil {
		return false, err
	}
	return ownedByJournal(previous, note), nil
}

func ownedByJournal(owner string, note moveNote) bool {
	owner = strings.TrimSpace(owner)
	return owner == note.FromBranch || owner == note.ToBranch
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
