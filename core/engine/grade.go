package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type gradeResult struct {
	*agent.Review
	Lines int `json:"lines"`
}

func (e *Engine) gradeTree() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "grade")
}

func (e *Engine) startGrade(ctx context.Context) error {
	if e.grade != nil || !e.canStart() {
		return nil
	}
	tasks, err := e.deps.Store.PendingGrades(ctx)
	if err != nil || len(tasks) == 0 {
		return err
	}
	task := tasks[0]
	meta, err := readCompare(task.Compare)
	if err != nil {
		return err
	}
	a := &attemptState{task: task, stage: "grade", round: 1, base: meta.Base, candidate: task.MergedCommit, worktree: e.gradeTree()}
	if err := e.openStage(ctx, a, "grade"); err != nil {
		return err
	}
	s := e.settings()
	s.Roles.Reviewer = meta.Grader
	e.startBackground(ctx, &e.grade, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runGrade(workCtx, a, s)
	})
	return nil
}

func (e *Engine) runGrade(ctx context.Context, a *attemptState, s Settings) error {
	err := e.executeGrade(ctx, a, s)
	cleanCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	err = errors.Join(err, e.removeTaskTree(cleanCtx, a.worktree, ""))
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(ctx.Err(), err)}
	}
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, a.runID, "grade", err, &s.Roles.Reviewer)
		e.providerMu.Unlock()
	}
	return e.closeStage(cleanCtx, a, err, "")
}

func (e *Engine) executeGrade(ctx context.Context, a *attemptState, s Settings) error {
	commit, err := e.deps.Git.CompareRef(ctx, a.task.GoalID, a.task.ID, "")
	if err != nil {
		return err
	}
	if commit == "" || commit != a.candidate {
		a.result = map[string]any{"unavailable": true, "error": "compare candidate ref is missing or differs from merged_commit"}
		return fmt.Errorf("compare candidate ref is missing or differs from merged_commit")
	}
	if err := e.removeTaskTree(ctx, a.worktree, ""); err != nil {
		return err
	}
	if err := e.deps.Git.AddWorktree(ctx, a.worktree, "", a.candidate); err != nil {
		return err
	}
	if err := e.gradePacket(ctx, a); err != nil {
		return err
	}
	lines, err := e.gradeLines(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	spec := e.agentSpecWith(ctx, a, "reviewer", s)
	spec.CacheKey = fmt.Sprintf("%s/%s/a%d/grade", a.task.GoalID, a.task.ID, a.task.Attempt)
	answer, err := agent.Run(ctx, spec)
	a.usage = store.Usage{Input: answer.Usage.Input, Output: answer.Usage.Output, CachedInput: answer.Usage.CachedInput}
	if err == nil && answer.Review == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if err == nil {
		_, err = e.reviewAssetSnapshot(a)
	}
	if answer.Review != nil {
		a.result = gradeResult{Review: answer.Review, Lines: lines}
	}
	return err
}

func (e *Engine) gradePacket(ctx context.Context, a *attemptState) error {
	if err := e.taskPacket(ctx, a); err != nil {
		return err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return err
	}
	a.submit = &agent.Submit{}
	for _, run := range runs {
		if run.Status != "succeeded" {
			continue
		}
		switch run.Stage {
		case "implement":
			var submit agent.Submit
			if err := json.Unmarshal([]byte(run.Result), &submit); err != nil {
				return err
			}
			a.submit = &submit
		case "gate":
			var result struct {
				Output string `json:"output"`
			}
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return err
			}
			a.gateOutput = result.Output
		}
	}
	a.submit.Dispositions = nil
	if err := loadAssetCapture(a, runs); err != nil {
		return err
	}
	return e.reviewPacket(ctx, a)
}

func (e *Engine) gradeLines(ctx context.Context, base, candidate string) (int, error) {
	if !fullObjectID(base) || !fullObjectID(candidate) {
		return 0, errors.New("grade requires full commit ids")
	}
	stat, err := e.deps.Git.Local(ctx, e.deps.ProjectPath, "diff", "--numstat", "--no-renames", "--no-ext-diff", "--no-textconv", "-z", base+".."+candidate, "--")
	if err != nil {
		return 0, err
	}
	lines := 0
	for _, row := range strings.Split(strings.TrimSuffix(stat, "\x00"), "\x00") {
		if row == "" {
			continue
		}
		fields := strings.SplitN(row, "\t", 3)
		if len(fields) != 3 {
			return 0, errors.New("invalid grade numstat row")
		}
		for _, field := range fields[:2] {
			if field == "-" {
				continue // Binary files have no line counts.
			}
			n, err := strconv.Atoi(field)
			if err != nil || n < 0 {
				return 0, fmt.Errorf("invalid grade numstat count %q", field)
			}
			lines += n
		}
	}
	return lines, nil
}

func (e *Engine) resetGrade(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Compare == "" {
			continue
		}
		runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
		if err != nil {
			return err
		}
		for _, run := range runs {
			if run.Stage != "grade" {
				continue
			}
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return e.removeTaskTree(ctx, e.gradeTree(), "")
}
