package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type mergedNext struct {
	Base              string           `json:"base"`
	Candidate         string           `json:"candidate"`
	GateRun           int64            `json:"gate_run,omitempty"`
	Kind              string           `json:"kind,omitempty"`
	PreviousBase      string           `json:"previous_base,omitempty"`
	PreviousCandidate string           `json:"previous_candidate,omitempty"`
	Files             []string         `json:"files,omitempty"`
	Commits           []string         `json:"commits,omitempty"`
	Markers           []conflictMarker `json:"markers,omitempty"`
}

type mergedTree struct {
	Next                                    mergedNext
	PreviousBase, PreviousCandidate, Output string
	Round                                   int
}

func mergeContinue(run store.Run) *mergedNext {
	if run.Stage != "merge" || run.Failure != graph.MergedGateFailed || run.Status != "failed" {
		return nil
	}
	var value struct {
		Continue *mergedNext `json:"continue"`
	}
	if json.Unmarshal([]byte(run.Result), &value) != nil {
		return nil
	}
	return value.Continue
}

func (e *Engine) continueMergedRound(a *attemptState) {
	tree := a.mergedTree
	a.keepReviewDispositions()
	a.base, a.candidate, a.round = tree.Next.Base, tree.Next.Candidate, tree.Round+1
	a.entry, a.restartedMerge, a.fromReview = "implement", false, false
	a.mergedGateDue = true
	a.continuedFrom, a.spentTokens, a.spentDuration = 0, 0, 0
	a.packet.BaseCommit = a.base
	a.packet.PriorFindings, a.packet.Dispositions = nil, nil
	a.gateOutput = tree.Output
	a.feedback = mergedRoundMessage(a.round, tree)
}

// Only a capture with no new commit may defer head sync to merge.
func unchangedMergedCapture(a *attemptState) bool {
	value, ok := a.result.(map[string]any)
	return a.mergedGateDue && a.mergedTree != nil && a.round == a.mergedTree.Round+1 && a.candidate == a.mergedTree.Next.Candidate && ok && value["unchanged"] == true
}

func (e *Engine) mergedCandidatePassed(ctx context.Context, a *attemptState) (bool, error) {
	if a.mergedTree == nil || a.round != a.mergedTree.Round+1 || a.candidate != a.mergedTree.Next.Candidate {
		return false, nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	return succeededCandidate(runs, a.mergedTree.PreviousCandidate), err
}

func mergedRoundMessage(round int, tree *mergedTree) string {
	return fmt.Sprintf("# Round %d\n\n# Merged tree\n통합 브랜치가 `%s`에서 `%s`로 움직였고 엔진이 그 head를 이 worktree에 병합했다 (HEAD `%s`). 병합한 tree의 gate가 실패했다(아래 출력). 후보가 원인이면 고친다. 후보가 건드리지 않은 곳의 실패(flake 등)면 고치지 말고 `submit.summary`에 근거(실패한 테스트·패키지, 후보 diff와 무관한 이유)를 적어 그대로 submit한다. 이제 diff의 기준 `base_commit`은 `%s`다.\n\n# Gate output\n%s", round, shortID(tree.PreviousBase), shortID(tree.Next.Base), shortID(tree.Next.Candidate), tree.Next.Base, tree.Output)
}

// This runs only inside implement, before any model request. Never discard
// implementer commits or edits, and never advance the integration branch here.
func (e *Engine) moveMergedTree(ctx context.Context, a *attemptState) error {
	if a.mergedTree == nil {
		return nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err == nil {
		err = repo.FastForwardTask(ctx, a.worktree, a.mergedTree.Next.Candidate, a.mergedTree.PreviousCandidate)
	}
	if err != nil {
		return &agent.RunError{Failure: string(graph.InternalError), Cause: err}
	}
	return nil
}

// The outer merge row precedes its nested gate rows in id order. Apply its
// continuation only after those rows have been checked against the old inputs.
func applyMergedNext(a *attemptState, run store.Run, gates []store.Run) error {
	if err := applyConflictNext(a, run); err != nil {
		return err
	}
	next := mergeContinue(run)
	if next == nil {
		return nil
	}
	if len(next.Base) != 40 || len(next.Candidate) != 40 || next.GateRun <= run.ID || len(gates) == 0 {
		return fmt.Errorf("merge %d invalid continue", run.ID)
	}
	gateRun := gates[len(gates)-1]
	if gateRun.ID != next.GateRun || gateRun.Failure != graph.MergedGateFailed || gateRun.Status != "failed" {
		return fmt.Errorf("merge %d continue gate mismatch", run.ID)
	}
	var value attemptRunResult
	if err := json.Unmarshal([]byte(gateRun.Result), &value); err != nil {
		return err
	}
	a.keepReviewDispositions()
	a.mergedTree = &mergedTree{Next: *next, PreviousBase: a.base, PreviousCandidate: a.candidate, Output: value.Output, Round: run.Round}
	a.base, a.candidate = next.Base, next.Candidate
	a.gateOutput, a.fromReview = value.Output, false
	a.mergedGateDue = true
	return nil
}
