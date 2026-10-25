package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func hasPullIntent(values []mergeValidated) bool {
	for _, v := range values {
		if v.Pull != nil {
			return true
		}
	}
	return false
}

func (e *Engine) pullCommands(ctx context.Context, run int64, records []gitops.CommandResult, err error) error {
	if run == 0 || len(records) == 0 {
		return err
	}
	write, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return errors.Join(err, e.writeNote(write, run, map[string]any{"gh": records}))
}

func (e *Engine) branchPulls(ctx context.Context, run int64, target pullIntent) ([]gitops.Pull, error) {
	if e.deps.Pulls == nil || target.Repo == "" || e.deps.Pulls.Repository() != target.Repo {
		return nil, fmt.Errorf("PR 게시 대상 저장소가 기록과 다릅니다: %s", target.Repo)
	}
	pulls, incomplete, records, err := e.deps.Pulls.PullsForBranch(ctx, target.Base, target.Branch)
	if err = e.pullCommands(ctx, run, records, err); err != nil {
		return nil, err
	}
	if incomplete {
		return nil, fmt.Errorf("PR 목록이 잘렸을 수 있습니다: %s", target.Branch)
	}
	var same []gitops.Pull
	for _, pr := range pulls {
		if !pr.IsCrossRepository {
			same = append(same, pr)
		}
	}
	return same, nil
}

func (e *Engine) pullHead(ctx context.Context, pr gitops.Pull) error {
	exists, err := e.deps.Git.CommitExists(ctx, pr.HeadRefOid)
	if err != nil || exists {
		return err
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	if err := e.deps.Git.FetchPullHead(ctx, remote, pr.Number); err != nil {
		return err
	}
	exists, err = e.deps.Git.CommitExists(ctx, pr.HeadRefOid)
	if err == nil && !exists {
		err = fmt.Errorf("PR #%d head 객체가 없습니다: %s", pr.Number, pr.HeadRefOid)
	}
	return err
}

func (e *Engine) attemptPull(ctx context.Context, values []mergeValidated, target pullIntent, pr gitops.Pull) (bool, error) {
	for _, v := range values {
		if v.Pull == nil || *v.Pull != target {
			continue
		}
		if pr.HeadRefOid == v.Commit {
			return true, nil
		}
		if err := e.pullHead(ctx, pr); err != nil {
			return false, err
		}
		included, err := e.deps.Git.IsAncestor(ctx, v.Commit, pr.HeadRefOid)
		if included || err != nil {
			return included, err
		}
	}
	return false, nil
}

func (e *Engine) activePulls(ctx context.Context, run int64, target pullIntent, values []mergeValidated) ([]gitops.Pull, error) {
	pulls, err := e.branchPulls(ctx, run, target)
	if err != nil {
		return nil, err
	}
	var active []gitops.Pull
	for _, pr := range pulls {
		if pr.State != "OPEN" || pr.AutoMergeRequest == nil {
			continue
		}
		if values != nil {
			belongs, err := e.attemptPull(ctx, values, target, pr)
			if err != nil {
				return nil, err
			}
			if !belongs {
				continue
			}
		}
		active = append(active, pr)
	}
	return active, nil
}

func (e *Engine) disablePulls(ctx context.Context, run int64, target pullIntent, values []mergeValidated) error {
	pulls, err := e.activePulls(ctx, run, target, values)
	if err != nil || len(pulls) == 0 {
		return err
	}
	for _, pr := range pulls {
		records, err := e.deps.Pulls.DisableAutoMerge(ctx, pr.Number)
		if err = e.pullCommands(ctx, run, records, err); err != nil {
			return err
		}
	}
	pulls, err = e.activePulls(ctx, run, target, values)
	if err != nil {
		return err
	}
	if len(pulls) > 0 {
		return fmt.Errorf("PR #%d auto-merge 꺼짐을 확인하지 못했습니다", pulls[0].Number)
	}
	return nil
}

func (e *Engine) disableAttemptPulls(ctx context.Context, a *attemptState) error {
	seen := map[pullIntent]bool{}
	for _, v := range a.validated {
		if v.Pull == nil || seen[*v.Pull] {
			continue
		}
		seen[*v.Pull] = true
		if err := e.disablePulls(ctx, a.runID, *v.Pull, a.validated); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) publishedIntent(ctx context.Context, run int64, v mergeValidated, head string) (string, string, bool, error) {
	if v.Pull != nil {
		return e.pullLanded(ctx, run, v, head)
	}
	included, err := e.deps.Git.IsAncestor(ctx, v.Commit, head)
	return v.Head, v.Commit, included, err
}

func (e *Engine) pullLanded(ctx context.Context, run int64, v mergeValidated, head string) (string, string, bool, error) {
	pulls, err := e.branchPulls(ctx, run, *v.Pull)
	if err != nil {
		return "", "", false, err
	}
	for _, pr := range pulls {
		if pr.State != "MERGED" {
			continue
		}
		belongs, err := e.attemptPull(ctx, []mergeValidated{v}, *v.Pull, pr)
		if err != nil {
			return "", "", false, err
		}
		if !belongs {
			continue
		}
		return e.landedPull(ctx, run, v, pr, head)
	}
	return "", "", false, nil
}

func (e *Engine) landedPull(ctx context.Context, run int64, v mergeValidated, pr gitops.Pull, head string) (string, string, bool, error) {
	if pr.MergeCommit == nil {
		return "", "", false, fmt.Errorf("PR #%d 병합 commit이 없습니다", pr.Number)
	}
	next := pr.MergeCommit.OID
	included, err := e.deps.Git.IsAncestor(ctx, next, head)
	if err != nil {
		return "", "", false, err
	}
	if !included {
		return "", "", false, fmt.Errorf("PR #%d 병합 commit의 main 포함을 확인하지 못했습니다", pr.Number)
	}
	if err := e.disablePulls(ctx, run, *v.Pull, nil); err != nil {
		return "", "", false, err
	}
	parents, err := e.deps.Git.CommitParents(ctx, next)
	if err != nil {
		return "", "", false, err
	}
	if len(parents) == 0 {
		return "", "", false, fmt.Errorf("PR #%d 병합 commit의 첫 부모가 없습니다", pr.Number)
	}
	if pr.HeadRefOid != v.Commit {
		commits, err := e.deps.Git.UpstreamLog(ctx, v.Commit, pr.HeadRefOid)
		if err != nil {
			return "", "", false, err
		}
		e.deps.Logger.Warn("PR 브랜치에 추가된 commit이 착륙했습니다", "run", run, "head", pr.HeadRefOid, "commits", commits)
		if run != 0 {
			if err := e.writeNote(ctx, run, map[string]any{"pull_added_commits": commits, "pull_head": pr.HeadRefOid}); err != nil {
				return "", "", false, err
			}
		}
	}
	return parents[0], next, true, nil
}

func (e *Engine) pullCommit(ctx context.Context, remote, branch, next string) (string, error) {
	prior, err := e.deps.Git.RemoteBranchHead(ctx, remote, branch)
	if err != nil || prior == "" || prior == next {
		return next, err
	}
	exists, err := e.deps.Git.CommitExists(ctx, prior)
	if err != nil {
		return "", err
	}
	if !exists {
		if _, err := e.deps.Git.Fetch(ctx, remote, branch); err != nil {
			return "", err
		}
	}
	included, err := e.deps.Git.IsAncestor(ctx, prior, next)
	if err != nil || included {
		return next, err
	}
	return e.deps.Git.JoinCommit(ctx, next, prior)
}

type pullPushError struct{ error }

// record persists the final joined commit before the remote can observe it.
func (e *Engine) openPull(ctx context.Context, run int64, remote string, v mergeValidated, title, body string, values []mergeValidated, record func(mergeValidated) error) (gitops.Pull, error) {
	next, err := e.pullCommit(ctx, remote, v.Pull.Branch, v.Commit)
	if err != nil {
		return gitops.Pull{}, err
	}
	v.Commit = next
	if err := record(v); err != nil {
		return gitops.Pull{}, err
	}
	prior, err := e.deps.Git.RemoteBranchHead(ctx, remote, v.Pull.Branch)
	if err != nil {
		return gitops.Pull{}, err
	}
	if prior != next {
		if err := e.deps.Git.PushCommit(ctx, remote, next, v.Pull.Branch); err != nil {
			return gitops.Pull{}, &pullPushError{err}
		}
	}
	pulls, err := e.branchPulls(ctx, run, *v.Pull)
	if err != nil {
		return gitops.Pull{}, err
	}
	for _, pr := range pulls {
		if pr.State == "OPEN" {
			return pr, nil
		}
	}
	values = append(append([]mergeValidated(nil), values...), v)
	for _, pr := range pulls {
		if pr.State != "MERGED" {
			continue
		}
		belongs, err := e.attemptPull(ctx, values, *v.Pull, pr)
		if belongs || err != nil {
			return gitops.Pull{}, err
		}
	}
	return e.createPull(ctx, run, *v.Pull, next, title, body)
}

func (e *Engine) createPull(ctx context.Context, run int64, target pullIntent, next, title, body string) (gitops.Pull, error) {
	path := filepath.Join(e.deps.ProjectPath, ".theora", "tmp")
	if err := os.MkdirAll(path, 0700); err != nil {
		return gitops.Pull{}, err
	}
	file, err := os.CreateTemp(path, "pull-*.md")
	if err != nil {
		return gitops.Pull{}, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return gitops.Pull{}, err
	}
	n, link, records, err := e.deps.Pulls.CreatePull(ctx, target.Base, target.Branch, title, file.Name())
	if noteErr := e.pullCommands(ctx, run, records, nil); noteErr != nil {
		return gitops.Pull{}, noteErr
	}
	if link == "" && err != nil {
		link = "https://" + target.Repo + "/pulls"
	}
	return gitops.Pull{Number: n, URL: link, HeadRefOid: next, State: "OPEN"}, pullRequestFailure(ctx, "pr create", link, records, err)
}

func (e *Engine) publishPull(ctx context.Context, a *attemptState, remote, head, next string) (bool, error) {
	code := a.budgetCodeCommit
	if code == "" {
		code = next
	}
	v := mergeValidated{Head: head, Commit: next, Code: code, Pull: &pullIntent{Repo: e.deps.Pulls.Repository(), Base: e.deps.Branch, Branch: a.branch}}
	goal, err := e.deps.Store.Goal(ctx, a.task.GoalID)
	if err != nil {
		return false, err
	}
	title := fmt.Sprintf("T-%d | %s", a.task.Seq, a.task.Title)
	body := fmt.Sprintf("G-%d | %s\n\n%s/%s\nattempt %d\n", goal.Seq, goal.Title, a.task.GoalID, a.task.ID, a.task.Attempt)
	pr, err := e.openPull(ctx, a.runID, remote, v, title, body, a.validated, func(v mergeValidated) error {
		if err := e.writeNote(ctx, a.runID, map[string]any{"merge_validated": v}); err != nil {
			return err
		}
		a.validated = append(a.validated, v)
		a.result.(*mergeResult).New = v.Commit
		return nil
	})
	var push *pullPushError
	if errors.As(err, &push) {
		code := pushExitCode(push.error)
		a.result.(*mergeResult).PushError = &code
		return false, nil
	}
	if err != nil || pr.Number == 0 {
		return err == nil, err
	}
	last := a.validated[len(a.validated)-1]
	return true, e.autoPull(ctx, a, pr, last.Commit)
}

type pullRequestError struct {
	operation, link string
	exit            int
}

func (r *pullRequestError) Error() string {
	return fmt.Sprintf("PR 착륙이 저장소에서 막혔다 (%s, exit %d, %s). 원문은 이 merge run의 gh 호출 기록 note에 있다. 저장소 설정(auto-merge·merge commit 허용·권한·검사)을 고친 뒤 답하면 같은 attempt의 merge를 다시 한다.", r.operation, r.exit, r.link)
}

func pullRequestFailure(ctx context.Context, operation, link string, records []gitops.CommandResult, err error) error {
	if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	exit := -1
	if len(records) > 0 {
		exit = records[len(records)-1].ExitCode
	}
	return &pullRequestError{operation, link, exit}
}

func (e *Engine) mergePull(ctx context.Context, a *attemptState) (err error) {
	e.mergeMu.Lock()
	defer e.unlockMerge()
	a.result = &mergeResult{}
	defer func() {
		if err != nil && len(a.validated) > 0 {
			err = e.leavePull(ctx, a, err)
		}
		var checks *pullCheckFailure
		var request *pullRequestError
		if errors.As(err, &checks) && ctx.Err() == nil {
			err = e.remoteGate(ctx, a, checks)
		} else if errors.As(err, &request) {
			a.question = request.Error()
			a.result.(*mergeResult).Question = a.question
			err = &agent.RunError{Failure: string(graph.NeedsInput), Cause: err}
		}
		if err == nil && a.merged != "" {
			a.question = ""
			e.advanceLocal(context.WithoutCancel(ctx))
			e.recordLessons(context.WithoutCancel(ctx), a)
			// 대기에서 돌아온 성공 결과도 게시 잠금 안에서 저장한다.
			write, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			err = e.closeStage(write, a, nil, "")
			cancel()
		}
	}()
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	warned := map[string]bool{}
	rerun := false
	for {
		if err := e.pullStage(ctx, a, remote, &rerun); err != nil {
			return err
		}
		if a.merged != "" {
			return nil
		}
		e.unlockMerge()
		err := e.waitPull(ctx, a, remote, warned)
		e.mergeMu.Lock()
		if err != nil || a.merged != "" {
			return err
		}
	}
}

func (e *Engine) waitPull(ctx context.Context, a *attemptState, remote string, warned map[string]bool) error {
	for {
		again, err := e.checkWaitingPull(ctx, a, remote)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var read *pullReadError
			if !errors.As(err, &read) {
				return err
			}
			key := read.operation
			if !warned[key] {
				e.deps.Logger.Warn("PR 착륙 조회 실패", "run", a.runID, "error", err)
				warned[key] = true
			}
		} else if a.merged != "" || again {
			return nil
		}
		if err := e.deps.Clock.Wait(ctx, 30*time.Second); err != nil {
			return err
		}
	}
}

func (e *Engine) pullStage(ctx context.Context, a *attemptState, remote string, rerun *bool) error {
	for tries := 0; tries < 4; tries++ {
		if _, err := e.refreshMergeMain(ctx, remote); err != nil {
			return err
		}
		head, err := e.mergeGateHead(ctx, a)
		if err != nil {
			return err
		}
		if included, err := e.finishPublished(ctx, a, head); included || err != nil {
			return err
		}
		result := a.result.(*mergeResult)
		result.HeadsTried = append(result.HeadsTried, head)
		result.ExpectedOld = head
		if completed, err := e.unchangedPull(ctx, a, remote, head); completed || err != nil {
			return err
		}
		if reused, err := e.continuePull(ctx, a, head); reused || err != nil {
			return err
		}
		a.budgetCodeCommit = ""
		next, err := e.integrationCandidate(ctx, a, head, rerun)
		if err != nil {
			return err
		}
		if next == head {
			return e.finishEmptyPull(ctx, a, remote, head)
		}
		if ready, err := e.publishMerge(ctx, a, remote, head, next); ready || err != nil {
			return err
		}
	}
	return &agent.RunError{Failure: string(graph.MergeRaced)}
}

func (e *Engine) unchangedPull(ctx context.Context, a *attemptState, remote, head string) (bool, error) {
	if a.candidate != a.base || a.mergedGateDue {
		return false, nil
	}
	included, err := e.deps.Git.IsAncestor(ctx, a.candidate, head)
	if err != nil || !included {
		return false, err
	}
	return true, e.finishEmptyPull(ctx, a, remote, head)
}

func (e *Engine) finishEmptyPull(ctx context.Context, a *attemptState, remote, head string) error {
	if hasPullIntent(a.validated) {
		for _, v := range a.validated {
			if v.Pull == nil {
				continue
			}
			if err := e.disablePulls(ctx, a.runID, *v.Pull, nil); err != nil {
				return err
			}
		}
		if _, err := e.refreshMergeMain(ctx, remote); err != nil {
			return err
		}
		var err error
		head, err = e.mergeGateHead(ctx, a)
		if err != nil {
			return err
		}
		if included, err := e.finishPublished(ctx, a, head); included || err != nil {
			return err
		}
		included, err := e.deps.Git.IsAncestor(ctx, a.candidate, head)
		if err != nil {
			return err
		}
		if !included {
			return fmt.Errorf("무변경 완료 확인 중 main이 후보를 포함하지 않게 됐습니다")
		}
	}
	result := a.result.(*mergeResult)
	result.ExpectedOld, result.New, a.merged = head, head, head
	return nil
}

func (e *Engine) continuePull(ctx context.Context, a *attemptState, head string) (bool, error) {
	if !a.restartedMerge {
		return false, nil
	}
	a.restartedMerge = false
	if len(a.validated) == 0 {
		return false, nil
	}
	v := a.validated[len(a.validated)-1]
	if v.Pull == nil || v.Head != head {
		return false, nil
	}
	pulls, err := e.branchPulls(ctx, a.runID, *v.Pull)
	if err != nil {
		return false, err
	}
	for _, pr := range pulls {
		if pr.State != "OPEN" || pr.HeadRefOid != v.Commit || pr.MergeStateStatus == "BEHIND" || pr.MergeStateStatus == "DIRTY" {
			continue
		}
		if err := e.writeNote(ctx, a.runID, map[string]any{"merge_validated": v}); err != nil {
			return false, err
		}
		a.budgetCodeCommit = v.Code
		return true, e.autoPull(ctx, a, pr, v.Commit)
	}
	return false, nil
}

type pullReadError struct {
	operation string
	err       error
}

func (err *pullReadError) Error() string { return err.operation + ": " + err.err.Error() }
func (err *pullReadError) Unwrap() error { return err.err }

func (e *Engine) checkWaitingPull(ctx context.Context, a *attemptState, remote string) (again bool, err error) {
	operation := "fetch"
	defer func() {
		var checks *pullCheckFailure
		var request *pullRequestError
		if err != nil && !errors.As(err, &checks) && !errors.As(err, &request) {
			err = &pullReadError{operation, err}
		}
	}()
	if _, err := e.refreshMergeMain(ctx, remote); err != nil {
		return false, err
	}
	operation = "head"
	head, err := e.mergeGateHead(ctx, a)
	if err != nil {
		return false, err
	}
	operation = "publication"
	if included, err := e.finishPublished(ctx, a, head); included || err != nil {
		return false, err
	}
	operation = "pr list"
	v := a.validated[len(a.validated)-1]
	pulls, err := e.branchPulls(ctx, a.runID, *v.Pull)
	if err != nil {
		return false, err
	}
	for _, pr := range pulls {
		if pr.State == "OPEN" {
			if pr.HeadRefOid != v.Commit || pr.MergeStateStatus == "BEHIND" || pr.MergeStateStatus == "DIRTY" {
				return true, nil
			}
			operation = "pr checks"
			return false, e.waitingPullChecks(ctx, a, pr)
		}
	}
	for _, pr := range pulls {
		if pr.State == "CLOSED" {
			belongs, err := e.attemptPull(ctx, a.validated, *v.Pull, pr)
			if err != nil {
				return false, err
			}
			if belongs {
				return false, &pullRequestError{"pr list: PR CLOSED", pr.URL, 0}
			}
		}
	}
	return true, nil
}

func (e *Engine) leavePull(ctx context.Context, a *attemptState, cause error) error {
	check, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	err := e.disableAttemptPulls(check, a)
	if err == nil {
		remote, readErr := e.mainRemote(check)
		err = readErr
		if err == nil {
			_, err = e.refreshMergeMain(check, remote)
		}
		if err == nil {
			head, readErr := e.mergeGateHead(check, a)
			err = readErr
			if err == nil {
				included, readErr := e.finishPublished(check, a, head)
				err = readErr
				if included && err == nil {
					return nil
				}
			}
		}
	}
	if err != nil {
		result := a.result.(*mergeResult)
		result.PublicationUnknown, result.Continue = true, nil
		return &agent.RunError{Failure: string(graph.Interrupted), Cause: err}
	}
	return cause
}
