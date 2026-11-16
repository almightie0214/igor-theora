package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func conflictResult(result any) bool {
	data, err := json.Marshal(result)
	if err != nil {
		return false
	}
	var value attemptRunResult
	return json.Unmarshal(data, &value) == nil && value.Continue != nil
}

func continuedCaptureConflict(kind graph.Failure, result any) bool {
	return (kind == graph.MergeConflict || kind == graph.ConflictUnresolved) && conflictResult(result)
}

const maxConflictRounds = 2

func conflictContinue(run store.Run) *mergedNext {
	if run.Status != "failed" || (run.Failure != graph.MergeConflict && run.Failure != graph.ConflictUnresolved) {
		return nil
	}
	if run.Stage != "merge" && run.Stage != "capture" {
		return nil
	}
	var value attemptRunResult
	if json.Unmarshal([]byte(run.Result), &value) != nil || value.Continue == nil || value.AfterAbort != nil {
		return nil
	}
	if value.Continue.Kind != "conflict" && value.Continue.Kind != "conflict_unresolved" {
		return nil
	}
	return value.Continue
}

// Count opened rounds, not stage retries or continued rows.
// A requestless future row can precede its trigger's reset, so count only ordinary rounds through the active round.
func roundCounts(runs []store.Run, through int) (ordinary, conflicts int) {
	ordinary = 1
	seen := map[int]bool{1: true}
	var trigger store.Run
	for _, run := range runs {
		if integrationGate(run) {
			continue
		}
		if conflictContinue(run) != nil {
			conflicts++
		}
		if run.Stage != "implement" {
			trigger = run
			continue
		}
		if seen[run.Round] || run.Round > through {
			continue
		}
		seen[run.Round] = true
		if trigger.Failure == graph.GateFailed || trigger.Failure == graph.ReviewRejected || mergeContinue(trigger) != nil {
			ordinary++
		}
	}
	return ordinary, conflicts
}

func (e *Engine) attemptRoundCounts(ctx context.Context, a *attemptState) (int, int, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return 0, 0, err
	}
	ordinary, conflicts := roundCounts(runs, a.round)
	return ordinary, conflicts, nil
}

func (e *Engine) openConflict(ctx context.Context, a *attemptState, head string, files []string, markers []conflictMarker) error {
	_, count, err := e.attemptRoundCounts(ctx, a)
	if err != nil {
		return err
	}
	if count >= maxConflictRounds {
		return &agent.RunError{Failure: string(graph.MergeConflict)}
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	commits, err := repo.UpstreamLog(ctx, a.base, head)
	if err != nil {
		return err
	}
	previous := a.candidate
	if previous == "" && a.conflictTree != nil {
		previous = a.conflictTree.Next.PreviousCandidate
	}
	next := &mergedNext{Kind: "conflict", Base: head, PreviousBase: a.base, PreviousCandidate: previous, Files: files, Commits: commits, Markers: markers}
	kind := graph.MergeConflict
	if len(markers) != 0 {
		kind, next.Kind = graph.ConflictUnresolved, "conflict_unresolved"
		if a.conflictTree != nil {
			next.Base = a.conflictTree.Next.Base
			next.PreviousBase = a.conflictTree.Next.PreviousBase
			next.Files, next.Commits = a.conflictTree.Next.Files, a.conflictTree.Next.Commits
		}
	}
	if result, ok := a.result.(*mergeResult); ok {
		result.Continue = next
	} else {
		a.result = map[string]any{"continue": next}
	}
	a.conflictTree = &mergedTree{Next: *next, Round: a.round}
	return &agent.RunError{Failure: string(kind)}
}

func sameAsInterrupted(run store.Run) bool {
	return run.Status == "interrupted" || run.Failure == graph.ProviderUnavailable || run.Failure == graph.ProviderRejected
}

func applyCaptureResult(a *attemptState, run store.Run, value attemptRunResult) error {
	if conflictContinue(run) != nil {
		return applyConflictNext(a, run)
	}
	if value.CandidateCommit == "" {
		if sameAsInterrupted(run) {
			return nil
		}
		return fmt.Errorf("capture candidate missing")
	}
	a.candidate = value.CandidateCommit
	if value.Synced != nil {
		if value.Synced.Candidate != a.candidate || len(value.Synced.Base) != 40 {
			return fmt.Errorf("capture synced result invalid")
		}
		a.base = value.Synced.Base
	}
	return nil
}

func (e *Engine) continueConflictRound(a *attemptState) {
	tree := a.conflictTree
	a.keepReviewDispositions()
	a.base, a.candidate, a.round = tree.Next.Base, tree.Next.PreviousCandidate, tree.Round+1
	a.entry, a.fromReview = "implement", false
	a.mergedGateDue = false
	a.mergedTree = nil
	a.packet.BaseCommit = a.base
	a.packet.PriorFindings, a.packet.Dispositions = nil, nil
	a.feedback = conflictRoundMessage(a.round, tree.Next)
}

func conflictRoundMessage(round int, next mergedNext) string {
	if next.Kind == "conflict_unresolved" {
		text := fmt.Sprintf("# Round %d\n\n# Conflict markers left\n표식을 전부 지우고 다시 submit하라.\n", round)
		for _, marker := range next.Markers {
			text += fmt.Sprintf("- %s: %v\n", marker.File, marker.Lines)
		}
		return text
	}
	return fmt.Sprintf("# Round %d\n\n# Merge conflict\n통합 브랜치가 `%s`에서 `%s`로 움직였고 엔진이 그 head를 이 worktree에 병합하려 했으나 아래 파일에서 충돌했다. worktree에는 git 충돌 표식(`<<<<<<<`, `=======`, `>>>>>>>`)이 남아 있다. 각 파일의 표식을 풀어 두 변경의 의도를 모두 지켜라. 그 사이 들어온 커밋은 아래와 같다. 다 풀면 자기가 바꾼 패키지의 테스트를 돌리고 `submit`하라. 이제 diff의 기준 `base_commit`은 `%s`다.\n\n# Conflict files\n%s\n\n# Upstream commits\n%s", round, shortID(next.PreviousBase), shortID(next.Base), next.Base, strings.Join(next.Files, "\n"), strings.Join(next.Commits, "\n"))
}

// Runs inside the implement row before its first request.
func (e *Engine) moveConflictTree(ctx context.Context, a *attemptState) error {
	if a.conflictTree == nil || a.round != a.conflictTree.Round+1 {
		return nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	next := a.conflictTree.Next
	if next.Kind == "conflict_unresolved" {
		if repo.PendingMerge(ctx, a.worktree) {
			return nil
		}
		included, err := repo.IsAncestor(ctx, next.Base, head)
		if err != nil || included {
			return err
		}
	} else {
		if head != next.PreviousCandidate {
			return e.adoptConflictCommit(ctx, a, repo, head, next)
		}
		if repo.PendingMerge(ctx, a.worktree) {
			return nil
		}
	}
	files, err := repo.MergeHead(ctx, a.worktree, next.Base)
	if err != nil {
		return err
	}
	if len(files) == 0 && next.Kind != "conflict_unresolved" {
		a.capturedHead, err = e.treeHead(ctx, a.worktree)
		if err != nil {
			return err
		}
	}
	return nil
}

func applyConflictNext(a *attemptState, run store.Run) error {
	next := conflictContinue(run)
	if next == nil {
		return nil
	}
	if len(next.Base) != 40 || len(next.PreviousBase) != 40 || (len(next.PreviousCandidate) != 40 && !(next.Kind == "conflict_unresolved" && next.PreviousCandidate == "")) || next.Candidate != "" {
		return fmt.Errorf("run %d invalid conflict continue", run.ID)
	}
	a.keepReviewDispositions()
	a.conflictTree = &mergedTree{Next: *next, Round: run.Round}
	a.mergedTree = nil
	a.base, a.candidate, a.fromReview = next.Base, next.PreviousCandidate, false
	a.mergedGateDue = false
	return nil
}

func (e *Engine) abortConflict(ctx context.Context, a *attemptState) error {
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return err
	}
	if !repo.PendingMerge(ctx, a.worktree) {
		return nil
	}
	if a.conflictTree == nil {
		return fmt.Errorf("pending merge without conflict continuation")
	}
	if err := repo.AbortMerge(ctx, a.worktree); err != nil {
		return err
	}
	next := a.conflictTree.Next
	a.base, a.candidate = next.PreviousBase, next.PreviousCandidate
	a.afterAbort = &mergedNext{Base: a.base, Candidate: a.candidate}
	return e.dropConflictMarkers(ctx, repo, a.worktree)
}
