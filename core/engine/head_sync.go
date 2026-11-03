package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type headSyncNote struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Outcome   string `json:"outcome"`
	Candidate string `json:"candidate"`
}

// Leaves edits and active merges alone; a clean-tree conflict is aborted here, and capture opens the conflict round.
func (e *Engine) inspectHead(ctx context.Context, repo Git, head, worktree, base string) (*headSyncNote, error) {
	note := &headSyncNote{From: base, To: head, Outcome: "same"}
	if head == base {
		return note, nil
	}
	if repo.PendingMerge(ctx, worktree) {
		note.Outcome = "pending_merge"
		return note, nil
	}
	dirty, err := repo.Dirty(ctx, worktree)
	if err != nil {
		return nil, err
	}
	if dirty {
		note.Outcome = "dirty"
		return note, nil
	}
	files, err := repo.MergeHead(ctx, worktree, head)
	if errors.Is(err, gitops.ErrMergeRefused) {
		note.Outcome = "dirty"
		return note, nil
	}
	if err != nil {
		return nil, err
	}
	if len(files) != 0 || repo.PendingMerge(ctx, worktree) {
		if err := repo.AbortMerge(ctx, worktree); err != nil {
			return nil, err
		}
		note.Outcome = "conflict"
		return note, nil
	}
	note.Outcome = "merged"
	note.Candidate, err = repo.WorktreeHead(ctx, worktree)
	return note, err
}

func (e *Engine) prepareOpeningSync(ctx context.Context, a *attemptState) error {
	if !a.syncHead {
		return nil
	}
	return e.syncOpeningImplement(ctx, a)
}

func (e *Engine) syncOpeningImplement(ctx context.Context, a *attemptState) error {
	if err := e.moveMergedTree(ctx, a); err != nil {
		return err
	}
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return err
	}
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return err
	}
	note, err := e.inspectHead(ctx, repo, head, a.worktree, a.base)
	if err != nil {
		return err
	}
	if note.Outcome == "merged" {
		a.base = note.To
		if a.round >= 2 && a.candidate != "" {
			a.candidate = note.Candidate
		}
		a.packet.BaseCommit = a.base
	}
	if text := headSyncText(*note); text != "" {
		a.feedback += "\n" + text
	}
	a.syncHead = false
	return nil
}

func headSyncText(note headSyncNote) string {
	switch note.Outcome {
	case "same":
		return ""
	case "merged":
		return fmt.Sprintf("통합 브랜치가 `%s`에서 `%s`로 움직여 엔진이 그 head를 이 worktree에 병합했다 (HEAD `%s`). diff의 기준은 이제 `%s`다.", shortID(note.From), shortID(note.To), shortID(note.Candidate), note.To)
	default:
		text := fmt.Sprintf("통합 head `%s`가 이 worktree에 병합되지 않았다 (`%s`). base는 `%s` 그대로라 그 사이 main에 들어간 선행 Task 변경은 worktree에 없을 수 있다. 다시 prepare·동기화를 요청하지 말고 작업을 마쳐 submit하라. 엔진이 capture(무변경 병합 tree round면 merge)에서 그때의 통합 head를 반영하고, 충돌하면 같은 attempt의 충돌 round를 연다. 선행 변경이 필요한 검사는 그 뒤 확인한다.", note.To, note.Outcome, note.From)
		if note.Outcome == "pending_merge" {
			text += " 진행 중인 병합이 있으니 충돌 표식을 풀어 그 병합을 먼저 마친다(표식이 남으면 capture가 commit 전에 `conflict_unresolved` round로 돌려보낸다)."
		}
		return text
	}
}

func succeededCandidate(runs []store.Run, candidate string) bool {
	return successfulCandidate(runs, candidate) != nil
}

func successfulCandidate(runs []store.Run, candidate string, checksKey ...string) *store.Run {
	for i := len(runs) - 1; i >= 0; i-- {
		run := &runs[i]
		if run.Stage == "gate" && !integrationGate(*run) && run.Status == "succeeded" && run.CandidateCommit == candidate {
			if len(checksKey) == 0 {
				return run
			}
			var value struct {
				ChecksKey string `json:"checks_key"`
			}
			if json.Unmarshal([]byte(run.Result), &value) == nil && value.ChecksKey == checksKey[0] {
				return run
			}
		}
	}
	return nil
}

func (e *Engine) candidatePassed(ctx context.Context, a *attemptState) (bool, error) {
	return e.candidateChecksPassed(ctx, a, a.candidate)
}

func (e *Engine) candidateChecksPassed(ctx context.Context, a *attemptState, candidate string) (bool, error) {
	key, err := candidateChecksKey(a)
	if err != nil {
		return false, err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	run := successfulCandidate(runs, candidate, key)
	if run == nil {
		return false, nil
	}
	var value struct{ Output string }
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return false, err
	}
	a.gateOutput = value.Output
	return true, nil
}

func candidateChecksKey(a *attemptState) (string, error) {
	type pair struct {
		File  string   `json:"file"`
		Check []string `json:"check"`
	}
	pairs := []pair{}
	if a.submit != nil {
		for _, entry := range a.submit.Adjacent {
			if entry.Rule != "2a" {
				continue
			}
			if adjacentProduction(entry.File) {
				pairs = append(pairs, pair{entry.File, entry.Check})
				continue
			}
			for _, production := range a.submit.Adjacent {
				if production.Rule == "2a" && adjacentProduction(production.File) && path.Dir(adjacentPath(production.File)) == path.Dir(adjacentPath(entry.File)) {
					pairs = append(pairs, pair{production.File, entry.Check})
				}
			}
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if cmp := strings.Compare(a.File, b.File); cmp != 0 {
			return cmp
		}
		return slices.Compare(a.Check, b.Check)
	})
	checks := append([][]string{}, a.task.Checks...)
	data, err := json.Marshal(struct {
		Checks   [][]string `json:"checks"`
		Adjacent []pair     `json:"adjacent"`
		Base     string     `json:"base"`
	}{checks, pairs, a.base})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
