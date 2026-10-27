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

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskHeadIntent struct {
	Round  int          `json:"round"`
	From   string       `json:"from"`
	Target string       `json:"target"`
	State  taskGitState `json:"state"`
	Clean  bool         `json:"clean"`
}

func (e *Engine) recordHeadIntent(ctx context.Context, a *attemptState, target string) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	if len(runs) == 0 || a.gitExpected == nil {
		return fmt.Errorf("head sync expectation missing")
	}
	dirty, err := e.deps.Git.Dirty(ctx, a.worktree)
	if err != nil {
		return err
	}
	intent := taskHeadIntent{Round: a.round, From: a.base, Target: target, State: *a.gitExpected, Clean: !dirty && len(a.gitExpected.Operations) == 0}
	return e.writeNote(ctx, runs[len(runs)-1].ID, map[string]any{"task_git_head_intent": intent})
}

func (e *Engine) acceptHeadIntent(ctx context.Context, a *attemptState, runs []store.Run, state *taskGitState, after int64) (*taskGitState, error) {
	actual, err := e.deps.Git.TaskState(ctx, a.worktree, a.branch)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, e.markTaskGit(ctx, a, after, state, actual, err)
	}
	if state.Path != a.worktree || state.Branch != a.branch {
		return state, nil
	}
	if actual.Head == state.Head && slices.Equal(actual.Operations, state.Operations) {
		return state, nil
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID < after {
			break
		}
		matched, err := e.acceptHeadRun(ctx, a, state, actual, run, runs, after)
		if err != nil {
			return nil, err
		}
		if matched {
			return &taskGitState{Path: a.worktree, Branch: a.branch, Head: actual.Head}, nil
		}
	}
	return state, nil
}

func (e *Engine) acceptHeadRun(ctx context.Context, a *attemptState, state *taskGitState, actual gitops.TaskState, run store.Run, runs []store.Run, after int64) (bool, error) {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return false, err
	}
	for j := len(events) - 1; j >= 0; j-- {
		if events[j].Kind != "note" {
			continue
		}
		var note struct {
			Intent *taskHeadIntent `json:"task_git_head_intent"`
			State  *taskGitState   `json:"task_git_state"`
		}
		if err := json.Unmarshal([]byte(events[j].Payload), &note); err != nil {
			return false, err
		}
		if run.ID == after && note.State != nil {
			break
		}
		if note.Intent == nil || run.Round != a.round {
			continue
		}
		applied := headIntentApplied(a, state, actual, *note.Intent, run.ID, runs)
		if !matchesHeadIntent(a, state, *note.Intent) && !applied {
			continue
		}
		matched, err := e.applyHeadIntent(ctx, a, state, actual, *note.Intent, applied)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, e.markTaskGit(ctx, a, run.ID, state, actual, err)
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func matchesHeadIntent(a *attemptState, state *taskGitState, intent taskHeadIntent) bool {
	return intent.Round == a.round && intent.From == a.base && sameHeadState(intent.State, *state)
}

func sameHeadState(a, b taskGitState) bool {
	return a.Path == b.Path && a.Branch == b.Branch && a.Head == b.Head && slices.Equal(a.Operations, b.Operations)
}

func headIntentApplied(a *attemptState, state *taskGitState, actual gitops.TaskState, intent taskHeadIntent, id int64, runs []store.Run) bool {
	if intent.Round != a.round || !sameHeadState(intent.State, *state) {
		return false
	}
	if a.candidate != "" && a.candidate != actual.Head && (a.round != 1 || a.candidate != state.Head) {
		return false
	}
	for _, check := range a.headChecks {
		if check.run <= id || !matchesHeadResult(a, intent, check.note) {
			continue
		}
		for _, run := range runs {
			if run.ID == check.run && run.Round == a.round && run.Stage == "implement" {
				return true
			}
		}
	}
	return false
}

func matchesHeadResult(a *attemptState, intent taskHeadIntent, note headSyncNote) bool {
	return note.From == intent.From && note.To == intent.Target && note.To == a.base && note.Candidate == a.candidate
}

func (e *Engine) applyHeadIntent(ctx context.Context, a *attemptState, state *taskGitState, actual gitops.TaskState, intent taskHeadIntent, applied bool) (bool, error) {
	if !applied && intent.Clean && actual.Head == state.Head && slices.Equal(actual.Operations, []string{"MERGE_HEAD=" + intent.Target}) {
		if err := e.deps.Git.AbortMerge(ctx, a.worktree); err != nil {
			return false, err
		}
		note := headSyncNote{From: intent.From, To: intent.Target, Outcome: "conflict", Candidate: a.candidate}
		a.headNote = &note
		a.feedback += "\n" + headSyncText(note)
		a.syncHead = false
		return true, nil
	}
	parents, err := e.deps.Git.CommitParents(ctx, actual.Head)
	if err != nil {
		return false, err
	}
	dirty, err := e.deps.Git.Dirty(ctx, a.worktree)
	if err != nil {
		return false, err
	}
	if !intent.Clean || dirty || len(actual.Operations) != 0 || !slices.Equal(parents, []string{state.Head, intent.Target}) {
		return false, nil
	}
	if applied {
		return true, nil
	}
	a.base = intent.Target
	if a.round >= 2 && a.candidate != "" {
		a.candidate = actual.Head
	}
	a.packet.BaseCommit = a.base
	a.headNote = &headSyncNote{From: intent.From, To: intent.Target, Outcome: "merged", Candidate: a.candidate}
	a.feedback += "\n" + headSyncText(headSyncNote{From: intent.From, To: intent.Target, Outcome: "merged", Candidate: actual.Head})
	a.syncHead = false
	return true, nil
}

func appendRestartHead(a *attemptState, last store.Run) {
	if last.Stage != "implement" || a.entry != "implement" || a.gitExpected == nil || a.headNote != nil || a.headSyncedRound != a.round || len(a.headChecks) == 0 {
		return
	}
	note := a.headChecks[len(a.headChecks)-1].note
	if note.To != a.base {
		return
	}
	note.Candidate = a.gitExpected.Head
	a.feedback += "\n" + headSyncText(note)
}

func (e *Engine) readOpeningHead(ctx context.Context, a *attemptState, run store.Run, events []store.Event) error {
	if run.Stage != "implement" || run.BaseCommit == a.base || readHeadSync(events) != nil {
		return nil
	}
	if run.Status != "interrupted" {
		return fmt.Errorf("run %d head sync result missing", run.ID)
	}
	for _, event := range events {
		if event.Kind == agent.ModelRequest {
			return fmt.Errorf("run %d head sync result missing before request", run.ID)
		}
	}
	state, err := e.openingHeadState(ctx, a, run)
	if err != nil {
		return err
	}
	if a.base != run.BaseCommit || a.candidate != run.CandidateCommit {
		return fmt.Errorf("run %d head sync metadata mismatch", run.ID)
	}
	if a.headNote == nil {
		return fmt.Errorf("run %d head sync intent missing", run.ID)
	}
	if err := e.writeNote(ctx, run.ID, map[string]any{"head_sync": a.headNote, "task_git_state": state}); err != nil {
		return err
	}
	a.headNote = nil
	a.gitExpected = state
	return nil
}

func (e *Engine) openingHeadState(ctx context.Context, a *attemptState, run store.Run) (*taskGitState, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return nil, err
	}
	var prior []store.Run
	for _, item := range runs {
		if item.Attempt == a.task.Attempt && item.ID < run.ID {
			prior = append(prior, item)
		}
	}
	state, id, changed, err := e.taskGitNotes(ctx, prior, a.task.Attempt, a.round)
	if err != nil {
		return nil, err
	}
	if changed || state == nil {
		return nil, fmt.Errorf("run %d head sync expectation missing", run.ID)
	}
	state, err = e.acceptHeadIntent(ctx, a, prior, state, id)
	if err != nil {
		return nil, err
	}
	if err := e.verifyTaskGit(ctx, a, state, id); err != nil {
		return nil, err
	}
	return state, nil
}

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
	if err := e.beginTaskGit(ctx, a); err != nil {
		return err
	}
	if !a.syncHead {
		return nil
	}
	return e.syncOpeningImplement(ctx, a)
}

func (e *Engine) syncOpeningImplement(ctx context.Context, a *attemptState) error {
	if err := e.moveMergedTree(ctx, a); err != nil {
		return err
	}
	if a.mergedTree != nil {
		a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: a.mergedTree.Next.Candidate}
	}
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return err
	}
	head, err := e.attemptHead(ctx, a)
	if err != nil {
		return err
	}
	if head != a.base {
		if err := e.recordHeadIntent(ctx, a, head); err != nil {
			return err
		}
	}
	note, err := e.inspectHead(ctx, repo, head, a.worktree, a.base)
	if err != nil {
		return err
	}
	if note.Outcome == "merged" {
		a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: note.Candidate}
		a.base = note.To
		if a.round >= 2 && a.candidate != "" {
			a.candidate = note.Candidate
		}
		a.packet.BaseCommit = a.base
	}
	if text := headSyncText(*note); text != "" {
		a.feedback += "\n" + text
	}
	note.Candidate = a.candidate
	a.headNote = note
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

// Notes precede metadata validation: the new implement row already names the synced base and candidate, and the preceding row still names the old ones.
func applyHeadSync(a *attemptState, run store.Run, events []store.Event) error {
	note := readHeadSync(events)
	if note == nil || note.Outcome != "merged" || run.Stage == "prepare" {
		return nil
	}
	if note.From != a.base || len(note.To) != 40 {
		return fmt.Errorf("run %d head sync base mismatch", run.ID)
	}
	// Restore durable metadata first; judge a validated merge against remote main before old notes demand a worktree that may be gone.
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
