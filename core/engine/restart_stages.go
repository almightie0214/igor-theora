package engine

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) selectRestartEntry(ctx context.Context, a *attemptState, runs []store.Run, found bool) error {
	last := runs[len(runs)-1]
	a.entry = last.Stage
	if last.Stage == "implement" && (found || last.Round == 1) {
		selectImplementEntry(a, last.ID, found)
		return nil
	}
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
		a.entry, a.restartedMerge = "merge", true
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
		// Restarted review gets a newly filled task packet, not the implementer's
		// original packet prefix. Its findings/dispositions still come from runs.
		a.packetContext = ""
	}
	return nil
}

func fixTrigger(runs []store.Run) (store.Run, error) {
	if len(runs) < 2 {
		return store.Run{}, fmt.Errorf("fix implement has no preceding stage")
	}
	run := runs[len(runs)-2]
	if run.Stage != "gate" && run.Stage != "review" {
		return store.Run{}, fmt.Errorf("fix implement has no gate or review")
	}
	return run, nil
}

func (e *Engine) selectCaptureEntry(ctx context.Context, a *attemptState, last store.Run) error {
	repo, err := gitops.Open(ctx, e.deps.ProjectPath, a.branch)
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
	// Compare with the candidate before this capture, even if its result was
	// written just before process death.
	if head != previous {
		if head == a.candidate {
			// The capture result already records this HEAD. Do not insert another
			// capture row whose input candidate would be this same commit.
			a.entry = "gate"
		} else {
			a.capturedHead = head
		}
	}
	return nil
}

func integrationGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}
