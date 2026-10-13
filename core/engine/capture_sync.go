package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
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
	if a.captureSync != nil {
		return e.finishCaptureSync(ctx, a, *a.captureSync)
	}
	if err := e.captureCandidate(ctx, a); err != nil {
		return err
	}
	if unchangedMergedCapture(a) {
		return nil
	}
	head, err := e.goalHead(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	if head == a.base {
		return nil
	}
	return e.finishCaptureSync(ctx, a, captureSyncNote{From: a.base, To: head, Candidate: a.candidate})
}

// Every replacement capture writes the same intent before inspecting/mutating
// the worktree, so another interruption follows the identical durable path.
func (e *Engine) finishCaptureSync(ctx context.Context, a *attemptState, note captureSyncNote) error {
	if err := e.writeNote(ctx, a.runID, map[string]any{"capture_sync": note}); err != nil {
		return err
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	head, err := repo.WorktreeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	a.base, a.candidate = note.From, note.Candidate
	if err := e.checkBudgetCandidate(ctx, a); err != nil {
		return err
	}
	a.captureSync = nil
	if head != note.Candidate {
		parents, err := repo.CommitParents(ctx, head)
		if err != nil {
			return err
		}
		if len(parents) != 2 || parents[0] != note.Candidate || parents[1] != note.To || repo.PendingMerge(ctx, a.worktree) {
			return fmt.Errorf("capture sync HEAD does not match intent")
		}
		e.applySyncedCapture(a, note.To, head)
		return nil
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

// Complete a budget-only merge here, including a restart after the budget was
// staged but before the merge commit. The capture intent still owns both parents.
func mergeCaptureHead(ctx context.Context, repo Git, a *attemptState, head string) ([]string, error) {
	if !repo.PendingMerge(ctx, a.worktree) {
		if _, err := repo.MergeHead(ctx, a.worktree, head); err != nil {
			return nil, err
		}
	}
	if !repo.PendingMerge(ctx, a.worktree) {
		return nil, nil
	}
	if _, err := repo.ResolveBudgetConflict(ctx, a.worktree); err != nil {
		return nil, err
	}
	files, err := repo.ConflictFiles(ctx, a.worktree)
	if err != nil || len(files) != 0 {
		return files, err
	}
	_, err = repo.Capture(ctx, a.worktree, gitops.Message{Summary: "Merge task candidate", Task: a.task.GoalID + "/" + a.task.ID, Attempt: a.task.Attempt, Round: a.round})
	return nil, err
}

func (e *Engine) applySyncedCapture(a *attemptState, base, candidate string) {
	a.base, a.candidate = base, candidate
	a.packet.BaseCommit = base
	a.result = map[string]any{"candidate_commit": candidate, "synced": syncedTree{Base: base, Candidate: candidate}}
}
