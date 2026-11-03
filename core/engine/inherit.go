package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) prepare(ctx context.Context, a *attemptState) error {
	if err := e.history(ctx, a); err != nil {
		return err
	}
	if err := e.freshTree(ctx, a); err != nil {
		return err
	}
	// Lessons for every round of this attempt come from this base.
	a.packetBase = a.base
	if err := e.taskPacket(ctx, a); err != nil {
		return err
	}
	return e.selectRelevant(ctx, a)
}

func (e *Engine) freshTree(ctx context.Context, a *attemptState) error {
	if err := e.removePriorTrees(ctx, a.task); err != nil {
		return err
	}
	var base, head string
	var err error
	if a.task.Reverts != "" {
		base, head, err = e.revertStart(ctx, a.task.Reverts)
	} else {
		base, err = e.attemptHead(ctx, a)
		head = base
	}
	if err != nil {
		return err
	}
	a.base = base
	a.result = map[string]string{"base_commit": base, "head_commit": head}
	note := prepareTreeNote{Kind: "fresh", State: taskGitState{Path: a.worktree, Branch: a.branch, Head: head}, Base: base, Journal: a.runID}
	if err := e.writeNote(ctx, a.runID, map[string]any{"task_git_prepare": note}); err != nil {
		return err
	}
	if err := e.deps.Git.AddWorktree(ctx, a.worktree, a.branch, head); err != nil {
		return err
	}
	a.gitExpected = &note.State
	if err := e.verifyTaskGit(ctx, a, a.gitExpected, a.runID); err != nil {
		return err
	}
	return e.recordTaskGit(ctx, a)
}

type prepareTreeNote struct {
	Kind    string       `json:"kind"`
	State   taskGitState `json:"state"`
	Tree    string       `json:"tree,omitempty"`
	Base    string       `json:"base"`
	Journal int64        `json:"journal"`
}

func recordedCommit(runs []store.Run, attempt int, skip int64) (commit, base string) {
	base = latestBase(runs, attempt, skip)
	var best int64
	for _, run := range runs {
		if run.ID == skip || run.Attempt != attempt || run.ID < best {
			continue
		}
		found, ok := recordedOnRun(run)
		if !ok {
			continue
		}
		best, commit = run.ID, found
	}
	if commit == "" {
		commit = base
	}
	return commit, base
}

func recordedOnRun(run store.Run) (string, bool) {
	var result attemptRunResult
	if json.Unmarshal([]byte(run.Result), &result) == nil && result.AfterAbort != nil {
		return result.AfterAbort.Candidate, true
	}
	if next := conflictContinue(run); next != nil {
		return next.PreviousCandidate, true
	}
	var value struct {
		Base      string `json:"base_commit"`
		Head      string `json:"head_commit"`
		Candidate string `json:"candidate_commit"`
		Continue  struct {
			Candidate string `json:"candidate"`
		} `json:"continue"`
	}
	if json.Unmarshal([]byte(run.Result), &value) != nil {
		return "", false
	}
	switch run.Stage {
	case "capture":
		if value.Candidate != "" {
			return value.Candidate, true
		}
		if run.CandidateCommit != "" {
			return run.CandidateCommit, true
		}
	case "implement":
		return run.CandidateCommit, run.CandidateCommit != ""
	case "merge":
		if value.Continue.Candidate != "" {
			return value.Continue.Candidate, true
		}
	case "prepare":
		return firstRecordedHead(value.Head, value.Base, run.BaseCommit)
	}
	return "", false
}

func firstRecordedHead(heads ...string) (string, bool) {
	for _, head := range heads {
		if head != "" {
			return head, true
		}
	}
	return "", false
}

func latestBase(runs []store.Run, attempt int, skip int64) string {
	var best int64
	base := ""
	for _, run := range runs {
		if run.ID == skip || run.Attempt != attempt || integrationGate(run) {
			continue
		}
		var value struct {
			Base       string      `json:"base_commit"`
			Continue   *mergedNext `json:"continue"`
			AfterAbort *mergedNext `json:"after_abort"`
			Synced     *syncedTree `json:"synced"`
		}
		_ = json.Unmarshal([]byte(run.Result), &value)
		found := value.Base
		if value.Synced != nil {
			found = value.Synced.Base
		}
		if mergeContinue(run) != nil || conflictContinue(run) != nil {
			found = value.Continue.Base
		}
		if value.AfterAbort != nil {
			found = value.AfterAbort.Base
		}
		if found == "" {
			found = run.BaseCommit
		}
		if found != "" && run.ID >= best {
			best, base = run.ID, found
		}
	}
	return base
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func (e *Engine) treeHead(ctx context.Context, worktree string) (string, error) {
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return "", err
	}
	return repo.WorktreeHead(ctx, worktree)
}
