package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) Reset(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.reset {
		return nil
	}
	if len(e.active) != 0 {
		return errors.New("cannot reset active attempts")
	}
	return e.resetTasks(ctx)
}

func (e *Engine) resetTasks(ctx context.Context) error {
	if err := validateDeps(e.deps); err != nil {
		return err
	}
	if _, err := e.mainRemote(ctx); err != nil {
		return err
	}
	e.resetRunTemp(ctx)
	e.resetWebCache(ctx)
	if err := os.RemoveAll(filepath.Join(e.deps.ProjectPath, ".theora", "browser")); err != nil {
		e.deps.Logger.Warn("remove browser profiles", "error", err)
	}
	if err := e.resetAssetState(ctx); err != nil {
		return err
	}
	if err := e.resetSideRuns(ctx); err != nil {
		return err
	}
	if err := e.interruptPausedComparisons(ctx); err != nil {
		return err
	}
	if err := e.resetRunningTasks(ctx); err != nil {
		return err
	}
	if _, err := e.deps.Git.PrepareIntegration(ctx); err != nil {
		return err
	}
	if err := e.resetTaskQuestions(ctx); err != nil {
		return err
	}
	e.reset = true
	return nil
}

func (e *Engine) resetRunningTasks(ctx context.Context) error {
	tasks, err := e.deps.Store.RunningTasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if err := e.interruptOpenRuns(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

// Manual cold startup pauses comparisons before the child exists; their open runs still need the process-death close, including event provenance.
// Do not put these Tasks into the running restart loop or admit them.
func (e *Engine) interruptPausedComparisons(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status != graph.Paused || task.Compare == "" {
			continue
		}
		if err := e.interruptOpenRuns(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

// Slot-free runs need initialization independently of running Task attempts.
func (e *Engine) resetSideRuns(ctx context.Context) error {
	for _, reset := range []func(context.Context) error{e.resetLanes, e.resetDesigner, e.resetRetro, e.resetCheck, e.resetGrade, e.resetWiki, e.resetCurator, e.resetGoalReview} {
		if err := reset(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Only paths computed from the validated task identity are eligible for deletion.
func (e *Engine) removePriorTrees(ctx context.Context, task graph.Task) error {
	runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
	if err != nil {
		return err
	}
	seen := make(map[int]bool)
	for _, run := range append(runs, store.Run{Attempt: task.Attempt}) {
		if seen[run.Attempt] {
			continue
		}
		seen[run.Attempt] = true
		path, branch := e.taskTree(task, run.Attempt)
		if err := errors.Join(os.RemoveAll(e.attemptOutputs(task, run.Attempt)), e.removeTaskTree(ctx, path, branch)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) removeTaskTree(ctx context.Context, path, branch string) error {
	if _, err := os.Lstat(path + ".owner"); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return e.deps.Git.RemoveWorktree(ctx, path, branch)
}

// salvage keeps the worktree changes as a patch named by the run that owned them, so a later failure cannot overwrite it.
func (e *Engine) salvage(ctx context.Context, a *attemptState) (string, error) {
	if a.base == "" {
		return "", nil
	}
	if _, err := os.Stat(a.worktree); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return "", err
	}
	path := filepath.Join(e.deps.ProjectPath, ".theora", "salvage", filepath.Base(a.worktree)+".patch")
	if last, ok := resumeLast(runs); ok {
		path = filepath.Join(e.deps.ProjectPath, ".theora", "salvage", fmt.Sprintf("%s-r%d.patch", filepath.Base(a.worktree), last.ID))
	}
	if _, err := e.deps.Git.Salvage(ctx, a.worktree, a.base, path); err != nil {
		return path, err
	}
	return path, nil
}

func (e *Engine) history(ctx context.Context, a *attemptState) error {
	return e.historyBefore(ctx, a, 0)
}

type historySalvage struct {
	runID int64
	stage string
	path  string
}

func (e *Engine) historyBefore(ctx context.Context, a *attemptState, before int64) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return err
	}
	var previous agent.PreviousAttempt
	var patch historySalvage
	for _, run := range runs {
		if run.ID == a.runID || before != 0 && run.ID >= before {
			continue
		}
		if err := readHistoryRun(run, &previous, &patch); err != nil {
			return err
		}
	}
	if previous.Failure != "" {
		e.loadHistorySalvage(a, patch, &previous)
		a.packet.Previous = &previous
	}
	return nil
}

func readHistoryRun(run store.Run, previous *agent.PreviousAttempt, patch *historySalvage) error {
	switch run.Failure {
	case graph.Interrupted:
		return nil
	case graph.ProviderUnavailable, graph.ProviderRejected:
		return readProviderHistory(run, previous, patch)
	}
	var value struct {
		Summary      string           `json:"summary"`
		Findings     []agent.Finding  `json:"findings"`
		SalvagePatch string           `json:"salvage_patch"`
		Output       string           `json:"output"`
		Checks       *candidateChecks `json:"candidate_checks"`
	}
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return fmt.Errorf("decode previous run: %w", err)
		}
	}
	switch run.Stage {
	case "implement":
		previous.Summary = value.Summary
	case "review":
		previous.Findings = value.Findings
		if (run.Failure == graph.GateFailed || run.Failure == graph.StoppedCheck) && value.Checks != nil {
			previous.GateOutput = value.Checks.Output
		}
	case "gate":
		previous.GateOutput = value.Output
	}
	if run.Failure != "" {
		previous.Failure = string(run.Failure)
	}
	if value.SalvagePatch != "" {
		*patch = historySalvage{runID: run.ID, stage: run.Stage, path: value.SalvagePatch}
	}
	return nil
}

func readProviderHistory(run store.Run, previous *agent.PreviousAttempt, patch *historySalvage) error {
	var value struct {
		SalvagePatch string `json:"salvage_patch"`
	}
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return fmt.Errorf("decode previous run: %w", err)
		}
	}
	if previous.Failure == "" {
		previous.Failure = string(run.Failure)
	}
	if value.SalvagePatch != "" {
		*patch = historySalvage{runID: run.ID, stage: run.Stage, path: value.SalvagePatch}
	}
	return nil
}

func (e *Engine) loadHistorySalvage(a *attemptState, patch historySalvage, previous *agent.PreviousAttempt) {
	if patch.path == "" {
		return
	}
	path := patch.path
	if !filepath.IsAbs(path) {
		if e.deps.ProjectPath != "" {
			path = filepath.Join(e.deps.ProjectPath, path)
		}
		var err error
		path, err = filepath.Abs(path)
		if err != nil {
			e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
				"run", patch.runID, "stage", patch.stage, "path", patch.path, "error", err)
			return
		}
	}
	files, err := agent.SummarizePatch(path)
	if err != nil {
		e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
			"run", patch.runID, "stage", patch.stage, "path", patch.path, "error", err)
		return
	}
	previous.SalvagePath = path
	previous.SalvageFiles = files
}
