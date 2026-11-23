package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type goalReviewMerge struct {
	agent.DiffRange
	Task  graph.Task
	Files []string
}

type goalReviewMiss struct {
	Finding   int    `json:"finding"`
	Task      string `json:"task"`
	ReviewRun int64  `json:"review_run"`
}

type goalReviewResult struct {
	Needs     string           `json:"needs,omitempty"`
	Findings  []agent.Finding  `json:"findings"`
	AddedTask string           `json:"added_task,omitempty"`
	Verdict   string           `json:"verdict"`
	Summary   string           `json:"summary"`
	Missed    []goalReviewMiss `json:"missed"`
}

// Called under mu. Unreviewed Tasks never enter the attempt admission list.
func (e *Engine) checkGoalReviews(ctx context.Context, ready []graph.TaskRef) ([]graph.TaskRef, error) {
	var out []graph.TaskRef
	for _, r := range ready {
		if r.ID != "goal-review" {
			out = append(out, r)
			continue
		}
		if e.pendingSwitch() {
			if e.ctl.allows(r) && e.goalReview == nil {
				e.switchHeld = append(e.switchHeld, r.GoalID+"/"+r.ID)
			}
			continue
		}
		fix, err := e.checkGoalReview(ctx, r)
		if err != nil {
			return nil, err
		}
		if fix {
			out = append(out, r)
		}
	}
	return out, nil
}

type goalReviewMeta struct {
	DesignHash string `json:"design_hash"`
	Head       string `json:"head"`
	Generation int64  `json:"generation"`
}

func parseGoalReviewMeta(raw string) (goalReviewMeta, bool) {
	var wire struct {
		DesignHash string `json:"design_hash"`
		Head       string `json:"head"`
		Generation *int64 `json:"generation"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &wire) != nil || wire.Generation == nil {
		return goalReviewMeta{}, false
	}
	return goalReviewMeta{DesignHash: wire.DesignHash, Head: wire.Head, Generation: *wire.Generation}, true
}

func withGoalReviewMeta(data []byte, meta goalReviewMeta) ([]byte, error) {
	var value map[string]json.RawMessage
	if len(data) > 0 {
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	value["design_hash"], _ = json.Marshal(meta.DesignHash)
	value["head"], _ = json.Marshal(meta.Head)
	value["generation"], _ = json.Marshal(meta.Generation)
	return json.Marshal(value)
}

func goalReviewTransientFailure(kind graph.Failure) bool {
	return kind == graph.ProviderUnavailable || kind == graph.ProviderRejected || kind == graph.Interrupted
}

func (e *Engine) checkGoalReview(ctx context.Context, r graph.TaskRef) (bool, error) {
	runs, err := e.deps.Store.RecentGoalReviewRuns(ctx, r, 2)
	if err != nil {
		return false, err
	}
	if len(runs) > 0 {
		run := runs[0]
		if e.goalReview != nil && e.goalReview.runID == run.ID {
			return false, nil // Do not dispatch a fix or restart before this worker joins.
		}
		if run.Status == "succeeded" && run.Result != "" {
			return e.applyGoalReview(ctx, r, run)
		}
		if run.Status == "running" {
			return false, nil
		}
		if len(runs) >= 2 {
			stopped, err := e.goalReviewRepeatStopped(ctx, r, runs[0], runs[1])
			if err != nil || stopped {
				return false, err
			}
		}
	}
	return false, e.startGoalReview(ctx, r)
}

func sameGoalReviewFailure(cur, prev store.Run) (goalReviewMeta, bool) {
	if cur.Status != "failed" || prev.Status != "failed" || cur.Failure == "" || cur.Failure != prev.Failure {
		return goalReviewMeta{}, false
	}
	if goalReviewTransientFailure(cur.Failure) {
		return goalReviewMeta{}, false
	}
	curMeta, curOK := parseGoalReviewMeta(cur.Result)
	prevMeta, prevOK := parseGoalReviewMeta(prev.Result)
	if !curOK || !prevOK || curMeta.DesignHash != prevMeta.DesignHash || curMeta.Head != prevMeta.Head {
		return goalReviewMeta{}, false
	}
	return curMeta, true
}

func (e *Engine) goalReviewRepeatStopped(ctx context.Context, r graph.TaskRef, cur, prev store.Run) (bool, error) {
	meta, same := sameGoalReviewFailure(cur, prev)
	if !same {
		return false, nil
	}
	goal, err := e.deps.Store.Goal(ctx, r.GoalID)
	if err != nil || store.DesignHash(goal.Design) != meta.DesignHash {
		return false, err
	}
	head, headErr := e.goalHead(ctx, r.GoalID)
	if headErr != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		e.deps.Logger.Warn("goal review head check failed", "task", r.GoalID+"/"+r.ID, "error", headErr)
	} else if head != meta.Head {
		return false, nil
	}
	state, err := e.deps.Store.TaskExecution(ctx, r)
	if err != nil || state.Generation != meta.Generation {
		return false, err
	}
	return true, e.deps.Store.RecordGoalReviewStopNotice(ctx, cur.ID, e.deps.Clock.Now())
}

func (e *Engine) applyGoalReview(ctx context.Context, r graph.TaskRef, run store.Run) (bool, error) {
	var value goalReviewResult
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return false, err
	}
	if value.Needs == "fix" {
		return true, nil
	}
	if value.Verdict != "pass" {
		return false, fmt.Errorf("Goal review %d has invalid result", run.ID)
	}
	return false, e.completeGoalReview(ctx, r)
}

func (e *Engine) completeGoalReview(ctx context.Context, r graph.TaskRef) error {
	task, err := e.deps.Store.Task(ctx, r)
	if err != nil {
		return err
	}
	if task.Status == graph.Done {
		return nil
	}
	head, err := e.goalHead(ctx, r.GoalID)
	if err != nil {
		return err
	}
	run, err := e.deps.Store.LastRun(ctx, r, "goal_review")
	if err != nil {
		return err
	}
	if err := e.requestCheck(ctx, task, run.ID, head); err != nil {
		return err
	}
	if err := e.deps.Store.CompleteReviewedTask(ctx, r.GoalID, r.ID, head, e.deps.Clock.Now()); err != nil {
		return err
	}
	e.Wake()
	return e.removeTaskWebCache(r.GoalID, r.ID)
}

func (e *Engine) startGoalReview(ctx context.Context, r graph.TaskRef) error {
	if e.pendingSwitch() || e.goalReview != nil || !e.canStart() || !e.ctl.allows(r) {
		return nil
	}
	goal, err := e.deps.Store.Goal(ctx, r.GoalID)
	if err != nil {
		return err
	}
	task, err := e.deps.Store.Task(ctx, r)
	if err != nil {
		return err
	}
	state, err := e.deps.Store.TaskExecution(ctx, r)
	if err != nil || !state.Selected {
		return err
	}
	designHash := store.DesignHash(goal.Design)
	id, design, err := e.deps.Store.StartGoalReviewRun(ctx, r.GoalID, r.ID, designHash, e.deps.Clock.Now())
	if err != nil || id == 0 {
		return err
	}
	goal.Design = design
	meta := goalReviewMeta{DesignHash: designHash, Generation: state.Generation}
	e.startBackground(ctx, &e.goalReview, &backgroundJob{runID: id}, func(workCtx context.Context) error {
		return e.runGoalReview(workCtx, task, goal, id, meta)
	})
	j := e.goalReview
	j.poll = func() error { return e.pollGoalReview(ctx, r, j) }
	return nil
}

// Runs under the tick lock even when the Task is absent from selected ready work.
func (e *Engine) pollGoalReview(parent context.Context, r graph.TaskRef, j *backgroundJob) error {
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	state, err := e.deps.Store.TaskExecution(ctx, r)
	if err != nil {
		return err
	}
	j.mu.Lock()
	if !state.Selected {
		j.userStop = true
	}
	stopped := j.userStop
	j.mu.Unlock()
	if stopped {
		j.cancel()
	}
	run, err := e.deps.Store.LastRun(ctx, r, "goal_review")
	if err != nil {
		return err
	}
	if run.ID != j.runID {
		return nil
	}
	if run.Status == "succeeded" {
		_, err = e.applyGoalReview(ctx, r, run)
	}
	if run.Status == "running" && run.Failure == graph.Interrupted {
		if stopped {
			return e.deps.Store.StopGoalReviewRun(ctx, run.ID, e.deps.Clock.Now())
		}
		return e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, "", e.deps.Clock.Now())
	}
	return err
}

func (e *Engine) runGoalReview(ctx context.Context, task graph.Task, goal graph.Goal, id int64, meta goalReviewMeta) error {
	j := e.goalReview // Published before launch; retained until this worker joins.
	// The reserved release snapshot holds main for the final Goal review.
	a := &attemptState{task: task, stage: "goal_review", runID: id, worktree: filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "release")}
	var result agent.Result
	head, err := e.goalHead(ctx, task.GoalID)
	a.base, a.candidate, meta.Head = head, head, head
	var packet string
	var ranges []agent.DiffRange
	if err == nil {
		packet, a.goalMerges, err = e.goalReviewPacket(ctx, goal, head, task.Allowed)
		for _, merge := range a.goalMerges {
			ranges = append(ranges, merge.DiffRange)
			a.reviewFiles = append(a.reviewFiles, merge.Files...)
		}
	}
	if err == nil {
		var assets string
		assets, a.assetRoot, err = e.goalReviewAssets(ctx, a)
		packet += assets
	}
	if err == nil {
		err = checkGoalReviewPacketSize(packet, e.reviewerContextTokens(ctx, a))
	}
	if err == nil {
		err = e.removeTaskTree(ctx, a.worktree, "")
	}
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", head)
	}
	if err == nil {
		spec := e.agentSpec(ctx, a, "reviewer")
		spec.Packet, spec.DiffRanges, spec.OutputDir = packet, ranges, ""
		result, err = e.runCLIReadOnly(ctx, spec, a.runID, head, "")
		err = e.guardReviewTree(ctx, a, result, err)
		if err == nil && result.Review == nil {
			err = &agent.RunError{Failure: string(graph.NoSubmit)}
		}
	}
	if ctx.Err() != nil {
		j.mu.Lock()
		stopped := j.userStop
		j.mu.Unlock()
		if !stopped || result.Review == nil {
			err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
		}
	}
	return e.finishGoalReviewWithMeta(ctx, a, meta, result, err)
}

func (e *Engine) finishGoalReview(ctx context.Context, a *attemptState, result agent.Result, err error) error {
	return e.finishGoalReviewWithMeta(ctx, a, goalReviewMeta{}, result, err)
}

func (e *Engine) finishGoalReviewWithMeta(ctx context.Context, a *attemptState, meta goalReviewMeta, result agent.Result, err error) error {
	task, id := a.task, a.runID
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var missed []goalReviewMiss
	if err == nil {
		missed, err = e.goalReviewMissed(writeCtx, a.goalMerges, result.Review.Findings)
	}
	if failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(task.GoalID+"/"+task.ID, id, "goal_review", err)
		e.providerMu.Unlock()
	}
	if err != nil && failure(err) == graph.Interrupted {
		e.deps.Logger.Warn("Goal review failed", "task", task.GoalID+"/"+task.ID, "run", id, "stage", "goal_review", "error", err)
		return e.interruptGoalReview(writeCtx, a)
	}
	status, kind, encoded, encodeErr := e.encodeGoalReviewOutcome(writeCtx, task, id, meta, result, missed, err)
	if encodeErr != nil {
		return encodeErr
	}
	finishErr := e.deps.Store.FinishRun(writeCtx, id, status, kind, string(encoded), e.deps.Clock.Now())
	cleanupErr := e.removeTaskTree(writeCtx, a.worktree, "")
	if finishErr == nil {
		e.recordReviewLessons(ctx, a, result.Review, missed)
	}
	return errors.Join(finishErr, cleanupErr)
}

func (e *Engine) encodeGoalReviewOutcome(ctx context.Context, task graph.Task, id int64, meta goalReviewMeta, result agent.Result, missed []goalReviewMiss, err error) (string, graph.Failure, []byte, error) {
	if err != nil {
		e.deps.Logger.Warn("Goal review failed", "task", task.GoalID+"/"+task.ID, "run", id, "stage", "goal_review", "error", err)
		kind := failure(err)
		var data []byte
		if kind == graph.InternalError || kind == graph.ContextOverflow {
			var encodeErr error
			data, encodeErr = withErrorField([]byte("null"), err)
			if encodeErr != nil {
				return "", "", nil, encodeErr
			}
		}
		encoded, encodeErr := reviewTreeResult(data, err)
		if encodeErr == nil {
			encoded, encodeErr = withGoalReviewMeta(encoded, meta)
		}
		return "failed", kind, encoded, encodeErr
	}
	review := result.Review
	value := goalReviewResult{Verdict: review.Verdict, Findings: review.Findings, Summary: review.Summary, Missed: missed}
	if review.Verdict == "changes_requested" {
		value.Needs, value.AddedTask = "fix", task.ID
	}
	encoded, encodeErr := json.Marshal(value)
	if encodeErr != nil {
		return "", "", nil, encodeErr
	}
	// Persist scope before the result so a partial failure cannot admit a fix with the old locks.
	if value.Needs == "fix" {
		files := make([]string, 0, len(review.Findings))
		for _, finding := range review.Findings {
			files = append(files, finding.File)
		}
		if err := e.deps.Store.SetGoalReviewTouches(ctx, task.GoalID, task.ID, files); err != nil {
			return "", "", nil, err
		}
	}
	return "succeeded", "", encoded, nil
}

func (e *Engine) interruptGoalReview(ctx context.Context, a *attemptState) error {
	if err := e.removeTaskTree(ctx, a.worktree, ""); err != nil {
		return err
	}
	// Keep durable ownership until collection or Reset reads the saved stop; parent cancellation alone cannot decide the final status.
	return e.deps.Store.InterruptGoalReviewRun(ctx, a.runID)
}

func (e *Engine) resetGoalReview(ctx context.Context) error {
	runs, err := e.deps.Store.RunningGoalReviewRuns(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		r := graph.TaskRef{GoalID: run.GoalID, ID: run.TaskID}
		state, err := e.deps.Store.TaskExecution(ctx, r)
		if err != nil {
			return err
		}
		if !state.Selected {
			path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "release")
			if err := e.removeTaskTree(ctx, path, ""); err != nil {
				return err
			}
			if err := e.deps.Store.StopGoalReviewRun(ctx, run.ID, e.deps.Clock.Now()); err != nil {
				return err
			}
			continue
		}
		if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, "", e.deps.Clock.Now()); err != nil {
			return err
		}
	}
	return e.resetGoalReviewResults(ctx)
}

// A durable PASS can outlive its worker and a later deselection, so initialization finishes it without a selected ready reentry.
func (e *Engine) resetGoalReviewResults(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.ID != "goal-review" || task.Attempt != 0 || task.Status != graph.ReadyStatus {
			continue
		}
		value, err := e.taskGoalReview(ctx, task)
		if err != nil {
			return err
		}
		if value != nil && value.Verdict == "pass" {
			if err := e.completeGoalReview(ctx, ref(task)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Each range is that Task's successful merge, never a continuous Goal diff.
func (e *Engine) goalReviewPacket(ctx context.Context, goal graph.Goal, head string, allowed []string) (string, []goalReviewMerge, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal review\n\n# Goal\n\nGoal %s: %s\n\n%s\n\n%s\n\n# Task\n\nID: goal-review\nTitle: Goal 전체 리뷰\n", goal.ID, goal.Title, goal.Spec, goal.Design)
	if len(allowed) > 0 {
		data, _ := json.Marshal(allowed)
		fmt.Fprintf(&b, "\nAllowed paths: %s\n", data)
	}
	fmt.Fprintf(&b, "\n# Repository\n\nMain branch: %s\nHead: %s\n\n# Task merges\n", e.deps.Branch, head)
	ranges, err := e.goalReviewMerges(ctx, goal.ID)
	if err != nil {
		return "", nil, err
	}
	var files []string
	for _, merge := range ranges {
		task, span, changed := merge.Task, merge.DiffRange, merge.Files
		fmt.Fprintf(&b, "\n%s %s..%s\nTitle: %s\n%s\nFiles:\n%s\n", task.ID, span.From, span.To, task.Title, task.Spec, strings.Join(changed, "\n"))
		files = append(files, changed...)
	}
	changed := sortedPaths(files)
	fmt.Fprintf(&b, "\n# Files now\n\n%s\n\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n", strings.Join(changed, "\n"))
	return b.String(), ranges, nil
}

func (e *Engine) goalReviewMerges(ctx context.Context, goal string) ([]goalReviewMerge, error) {
	tasks, err := e.deps.Store.Tasks(ctx, goal)
	if err != nil {
		return nil, err
	}
	var ranges []goalReviewMerge
	for _, task := range tasks {
		if task.ID == "goal-review" || task.Status != graph.Done {
			continue
		}
		span, found, err := MergeRange(ctx, e.deps.Store, task)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("Task %s has no successful merge range", task.ID)
		}
		changed, err := e.deps.Git.ChangedFiles(ctx, span.From, span.To)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, goalReviewMerge{DiffRange: span, Task: task, Files: changed})
	}
	return ranges, nil
}

func (e *Engine) goalReviewMissed(ctx context.Context, merges []goalReviewMerge, findings []agent.Finding) ([]goalReviewMiss, error) {
	missed := make([]goalReviewMiss, 0)
	for i, finding := range findings {
		if finding.Severity != "blocking" {
			continue
		}
		merge, err := e.latestGoalMerge(ctx, merges, finding.File)
		if err != nil {
			return nil, err
		}
		if merge == nil {
			continue
		}
		id, err := e.mergedReviewRun(ctx, merge.Task)
		if err != nil {
			return nil, err
		}
		missed = append(missed, goalReviewMiss{Finding: i + 1, Task: merge.Task.ID, ReviewRun: id})
	}
	return missed, nil
}

// An empty file selects across all merges, using recorded commits rather than registration or run order.
func (e *Engine) latestGoalMerge(ctx context.Context, merges []goalReviewMerge, file string) (*goalReviewMerge, error) {
	var latest *goalReviewMerge
	for i := range merges {
		merge := &merges[i]
		if file != "" && !slices.Contains(merge.Files, file) {
			continue
		}
		if latest != nil {
			after, err := e.deps.Git.IsAncestor(ctx, latest.To, merge.To)
			if err != nil {
				return nil, err
			}
			if !after {
				continue
			}
		}
		latest = merge
	}
	return latest, nil
}

func (e *Engine) mergedReviewRun(ctx context.Context, task graph.Task) (int64, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
	if err != nil {
		return 0, err
	}
	return store.MergedReviewRun(runs, task.MergedCommit)
}

func (e *Engine) taskGoalReview(ctx context.Context, task graph.Task) (*goalReviewResult, error) {
	if task.ID != "goal-review" {
		return nil, nil
	}
	run, err := e.deps.Store.LastRun(ctx, ref(task), "goal_review")
	if errors.Is(err, store.ErrRunNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if run.Status != "succeeded" || run.Result == "" {
		return nil, nil
	}
	var value goalReviewResult
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

func sortedPaths(files []string) []string {
	set := map[string]bool{}
	for _, file := range files {
		if file != "" {
			set[file] = true
		}
	}
	out := make([]string, 0, len(set))
	for file := range set {
		out = append(out, file)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) goalFixInput(ctx context.Context, a *attemptState) error {
	value, err := e.taskGoalReview(ctx, a.task)
	if err != nil || value == nil {
		return err
	}
	// Restart loads Goal findings before Task runs; a saved Task verdict supersedes them, including a verdict with no findings.
	if a.round == 1 && !a.fromReview && value.Needs == "fix" && len(value.Findings) > 0 {
		if !strings.Contains(a.feedback, "\n# Findings\n") {
			a.feedback += "\n" + agent.BuildRoundMessage(1, "", value.Findings)
		}
		a.findings = value.Findings
	}
	return nil
}

// An unchanged first candidate must reject every Goal review finding, not claim a fix without a change.
func (e *Engine) unchangedGoalFix(ctx context.Context, a *attemptState) (bool, error) {
	value, err := e.taskGoalReview(ctx, a.task)
	if err != nil || value == nil || value.Needs != "fix" {
		return false, err
	}
	if len(a.submit.Dispositions) != len(value.Findings) {
		return false, nil
	}
	for _, d := range a.submit.Dispositions {
		if d.Action != "rejected" {
			return false, nil
		}
	}
	return true, nil
}

func (e *Engine) goalFixReview(ctx context.Context, a *attemptState) error {
	a.packet.UnchangedFix = false
	a.goalAssetText, a.reviewAssetRoot = "", ""
	value, err := e.taskGoalReview(ctx, a.task)
	if err != nil || value == nil {
		return err
	}
	if value.Needs == "fix" {
		a.packet.UnchangedFix, err = e.sameContent(ctx, a.base, a.candidate)
		if err != nil {
			return err
		}
		return e.goalFixAssets(ctx, a)
	}
	return nil
}
