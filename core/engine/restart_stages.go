package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) selectRestartEntry(ctx context.Context, a *attemptState, runs []store.Run, found bool) error {
	if err := loadAssetCapture(a, runs); err != nil {
		return err
	}
	if selected, err := e.answeredEntry(ctx, a, runs); selected || err != nil {
		return err
	}
	last := runs[len(runs)-1]
	if selectLineEntry(a, last) {
		return nil
	}
	a.entry = last.Stage
	if selected, err := e.storedMergeEntry(ctx, a, runs, found); selected || err != nil {
		return err
	}
	if conflictStartsRound(a, last, found) {
		e.continueConflictRound(a)
		return nil
	}
	// A synced implement already opened the merged-tree fix round; keep its newer base and candidate instead of reopening the older continuation.
	if selected, err := e.syncedImplementEntry(ctx, a, last, found); selected || err != nil {
		return err
	}
	if mergedStartsRound(a, last, found) {
		e.continueMergedRound(a)
		return nil
	}
	if last.Stage == "implement" && (found || last.Round == 1) {
		selectImplementEntry(a, last, found)
		return nil
	}
	return e.selectLaterEntry(ctx, a, runs, last)
}

func (e *Engine) selectLaterEntry(ctx context.Context, a *attemptState, runs []store.Run, last store.Run) error {
	a.spentTokens, a.spentDuration = 0, 0
	if last.Stage == "implement" {
		var err error
		last, err = fixTrigger(runs)
		if err != nil {
			return err
		}
		a.entry, a.round = last.Stage, last.Round
	}
	if last.Stage == "merge" || last.Worktree == filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "integration") {
		a.entry = "merge"
	}
	if a.entry == "capture" {
		if err := e.selectCaptureEntry(ctx, a, last); err != nil {
			return err
		}
	}
	if a.entry != "capture" && a.candidate == "" {
		return fmt.Errorf("restart candidate missing")
	}
	if a.submit == nil {
		return fmt.Errorf("restart implement submission missing")
	}
	if a.entry == "review" {
		e.readReviewContinuation(ctx, a, runs)
		if a.reviewPrior == nil {
			a.packetContext = ""
		}
	}
	return nil
}

func fixTrigger(runs []store.Run) (store.Run, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage == "implement" {
			continue
		}
		if integrationGate(run) {
			continue
		}
		if run.Stage == "gate" || run.Stage == "review" || mergeContinue(run) != nil {
			return run, nil
		}
		break
	}
	return store.Run{}, fmt.Errorf("fix implement has no gate or review")
}

func (e *Engine) selectCaptureEntry(ctx context.Context, a *attemptState, last store.Run) error {
	if selected, err := e.captureSyncEntry(ctx, a, last); selected || err != nil {
		return err
	}
	if err := e.validateCaptureEntry(ctx, a, last); err != nil {
		return err
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	head, err := repo.Head(ctx)
	if err != nil {
		return err
	}
	previous := last.CandidateCommit
	if previous == "" {
		previous = a.base
	}
	// Compare with the candidate before this capture, even if its result was written just before process death.
	committed, err := e.capturedOnRestart(ctx, a, repo, head, previous)
	if err != nil {
		return err
	}
	if committed {
		if head == a.candidate && last.Status == "succeeded" {
			// Only a completed capture has finalized head sync; an interrupted result can record C before sync, so adopt C and finish the same round.
			a.entry = "gate"
		} else {
			a.capturedHead = head
		}
	}
	return nil
}

func (e *Engine) capturedOnRestart(ctx context.Context, a *attemptState, repo Git, head, previous string) (bool, error) {
	if a.conflictTree == nil || a.round != a.conflictTree.Round+1 {
		return head != previous, nil
	}
	included, err := repo.IsAncestor(ctx, a.conflictTree.Next.Base, head)
	if err != nil {
		return false, err
	}
	dirty, err := repo.Dirty(ctx, a.worktree)
	if err != nil {
		return false, err
	}
	return included && !repo.PendingMerge(ctx, a.worktree) && !dirty, nil
}

func loadAssetCapture(a *attemptState, runs []store.Run) error {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "capture" || run.Status != "succeeded" {
			continue
		}
		var value struct {
			Manifest string `json:"asset_manifest"`
			Root     string `json:"asset_root"`
			Digest   string `json:"asset_digest"`
		}
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return err
		}
		a.assetManifest, a.assetRoot, a.assetDigest = value.Manifest, value.Root, value.Digest
		return nil
	}
	return nil
}

func (e *Engine) assetReviewPassed(ctx context.Context, a *attemptState, candidate string) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "review" || run.Status != "succeeded" || run.CandidateCommit != candidate {
			continue
		}
		var value struct {
			Verdict string `json:"verdict"`
			Digest  string `json:"asset_digest"`
		}
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return false, err
		}
		return value.Verdict == "pass" && value.Digest == a.assetDigest, nil
	}
	return false, nil
}

func integrationGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}

func mergeQuestionRun(runs []store.Run) *store.Run {
	if len(runs) == 0 {
		return nil
	}
	last := runs[len(runs)-1]
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Round != last.Round || run.Attempt != last.Attempt || run.GoalID != last.GoalID || run.TaskID != last.TaskID {
			return nil
		}
		if integrationGate(run) || run.Stage == "implement" {
			continue
		}
		if run.Stage == "merge" && run.Failure == graph.NeedsInput {
			return &runs[i]
		}
		return nil
	}
	return nil
}

func (e *Engine) storedMergeEntry(ctx context.Context, a *attemptState, runs []store.Run, found bool) (bool, error) {
	last := runs[len(runs)-1]
	origin := mergeQuestionRun(runs)
	if origin == nil {
		return false, nil
	}
	events, err := e.deps.Store.Events(ctx, origin.ID)
	if err != nil {
		return false, err
	}
	stored := storedQuestionEvents(events)
	if !stored {
		answered, err := e.hasOperatorAnswer(ctx, origin.ID)
		if err != nil || !answered {
			return false, err
		}
	}
	a.entry = "implement"
	if last.Stage == "implement" && found {
		selectImplementEntry(a, last, found)
	} else {
		if stored {
			a.feedback = restartText(last.Failure, "implementer")
		} else {
			applyOperator(a, 0)
		}
		if last.Stage == "implement" {
			a.continuedFrom = last.ID
		}
	}
	return true, nil
}

func (e *Engine) answeredEntry(ctx context.Context, a *attemptState, runs []store.Run) (bool, error) {
	if source, err := e.unansweredImplement(ctx, runs); err != nil || source != nil {
		if err != nil {
			return false, err
		}
		if budgetLimit(*source) {
			applyBudgetOperator(a, source.ID)
		} else {
			id := source.ID
			if source.Stage == "merge" {
				id = 0
			}
			applyOperator(a, id)
		}
		if last := runs[len(runs)-1]; last.Stage == "implement" {
			a.continuedFrom = last.ID
		}
		return true, nil
	}

	return false, nil
}
