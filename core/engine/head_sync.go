package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type headSyncNote struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Outcome   string `json:"outcome"`
	Candidate string `json:"candidate"`
}

type headSyncCheck struct {
	run  int64
	note headSyncNote
}

// inspectHead leaves edits and active merges alone. Conflict on a clean tree
// is aborted here; capture is the place that opens a conflict round.
func (e *Engine) inspectHead(ctx context.Context, repo *gitops.Repo, goal, worktree, base string) (*headSyncNote, error) {
	head, err := e.goalHead(ctx, goal)
	if err != nil {
		return nil, err
	}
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

func (e *Engine) syncOpeningImplement(ctx context.Context, a *attemptState) error {
	if err := e.moveMergedTree(ctx, a); err != nil {
		return err
	}
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return err
	}
	note, err := e.inspectHead(ctx, repo, a.task.GoalID, a.worktree, a.base)
	if err != nil {
		return err
	}
	if note.Outcome == "merged" {
		a.base = note.To
		if a.round >= 2 && a.candidate != "" {
			a.candidate = note.Candidate
		}
		a.packet.BaseCommit = a.base
		a.feedback += "\n" + headSyncText(*note)
	}
	note.Candidate = a.candidate
	a.headNote = note
	a.syncHead = false
	return nil
}

func headSyncText(note headSyncNote) string {
	return fmt.Sprintf("통합 브랜치가 `%s`에서 `%s`로 움직여 엔진이 그 head를 이 worktree에 병합했다 (HEAD `%s`). diff의 기준은 이제 `%s`다.", shortID(note.From), shortID(note.To), shortID(note.Candidate), note.To)
}

func readHeadSync(events []store.Event) *headSyncNote {
	var latest *headSyncNote
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var value struct {
			Head *headSyncNote `json:"head_sync"`
		}
		if json.Unmarshal([]byte(event.Payload), &value) == nil && value.Head != nil {
			latest = value.Head
		}
	}
	return latest
}

// Notes precede metadata validation: the new implement row already names the
// synced base and candidate, whereas the preceding row still names the old ones.
func applyHeadSync(a *attemptState, run store.Run, events []store.Event) error {
	note := readHeadSync(events)
	if note == nil || note.Outcome != "merged" || run.Stage == "prepare" {
		return nil
	}
	if note.From != a.base || len(note.To) != 40 {
		return fmt.Errorf("run %d head sync base mismatch", run.ID)
	}
	// Restore durable metadata first. A validated merge must be judged against
	// remote main before old notes demand a task worktree that may be gone.
	a.headChecks = append(a.headChecks, headSyncCheck{run: run.ID, note: *note})
	a.base, a.candidate = note.To, note.Candidate
	a.acceptedBases = append(a.acceptedBases, note.To)
	a.headSyncedRound = run.Round
	return nil
}

func (e *Engine) checkHeadSync(ctx context.Context, a *attemptState) error {
	if len(a.headChecks) == 0 {
		return nil
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	for _, check := range a.headChecks {
		for _, commit := range []string{check.note.To, check.note.Candidate} {
			if commit == "" {
				continue
			}
			included, err := e.deps.Git.IsAncestor(ctx, commit, head)
			if err != nil {
				return err
			}
			if !included {
				return fmt.Errorf("run %d head sync does not match HEAD", check.run)
			}
		}
	}
	return nil
}

func succeededCandidate(runs []store.Run, candidate string) bool {
	for _, run := range runs {
		if run.Stage == "gate" && !integrationGate(run) && run.Status == "succeeded" && run.CandidateCommit == candidate {
			return true
		}
	}
	return false
}

func (e *Engine) candidatePassed(ctx context.Context, a *attemptState) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	return succeededCandidate(runs, a.candidate), err
}
