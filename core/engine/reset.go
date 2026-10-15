package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Reset selects continuation or discards interrupted work once before scheduling.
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
	if err := e.resetMain(ctx); err != nil {
		return err
	}
	e.resetRunTemp()
	if err := e.resetSideRuns(ctx); err != nil {
		return err
	}
	if err := e.interruptPausedComparisons(ctx); err != nil {
		return err
	}
	tasks, err := e.deps.Store.RunningTasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if err := e.interruptOpenRuns(ctx, task); err != nil {
			return err
		}
	}
	for _, task := range tasks {
		a, err := e.restartAttempt(ctx, task)
		if err != nil {
			e.deps.Logger.Warn("restart reset", "task", task.GoalID+"/"+task.ID, "attempt", task.Attempt, "reason", err.Error())
		}
		if a != nil && err == nil {
			e.continued[taskKey{task.GoalID, task.ID}] = a
			continue
		}
		// A failed restart leaves the worktree for the next prepare to judge.
		if err := e.transition(ctx, task, graph.Event{Kind: graph.Reset}); err != nil {
			return err
		}
	}
	if _, err := e.deps.Git.PrepareIntegration(ctx); err != nil {
		return err
	}
	e.reset = true
	return nil
}

// Manual cold startup pauses comparisons before the child exists. Their open
// runs still need the normal process-death close, including event provenance.
// Do not put these Tasks into the running restart/reset loop or admit them.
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
	for _, reset := range []func(context.Context) error{e.resetWatch, e.resetBrief, e.resetDesigner, e.resetRetro, e.resetMaestro, e.resetCurator, e.resetGoalReview} {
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
		if run.Stage == "maestro" || seen[run.Attempt] {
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

func (e *Engine) salvage(ctx context.Context, a *attemptState) (string, error) {
	if a.base == "" {
		return "", nil
	}
	if _, err := os.Stat(a.worktree); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	path := filepath.Join(e.deps.ProjectPath, ".theora", "salvage", filepath.Base(a.worktree)+".patch")
	n, err := e.deps.Git.Salvage(ctx, a.worktree, a.base, path)
	a.salvageBytes = n
	return path, err
}

func (e *Engine) history(ctx context.Context, a *attemptState) error {
	return e.historyBefore(ctx, a, 0)
}

func (e *Engine) historyBefore(ctx context.Context, a *attemptState, before int64) error {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return err
	}
	var previous agent.PreviousAttempt
	for _, run := range runs {
		if run.ID == a.runID || before != 0 && run.ID >= before {
			continue
		}
		if err := e.operatorAnswer(ctx, a, run.ID); err != nil {
			return err
		}
		if run.Stage == "maestro" {
			continue
		}
		if err := e.readHistoryRun(ctx, a, run, &previous); err != nil {
			return err
		}
	}
	if previous.Failure != "" {
		a.packet.Previous = &previous
	}
	return nil
}

func (e *Engine) readHistoryRun(ctx context.Context, a *attemptState, run store.Run, previous *agent.PreviousAttempt) error {
	switch run.Failure {
	case graph.Interrupted:
		return nil
	case graph.ProviderUnavailable, graph.ProviderRejected:
		return e.readProviderHistory(a, run, previous)
	case graph.NeedsInput:
		return e.operatorAnswer(ctx, a, run.ID)
	}
	var value struct {
		Summary      string          `json:"summary"`
		Findings     []agent.Finding `json:"findings"`
		SalvagePatch string          `json:"salvage_patch"`
		Output       string          `json:"output"`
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
	case "gate":
		var output gate.Text
		output.Add(value.Output)
		previous.GateOutput = output.String()
	}
	if run.Failure != "" {
		previous.Failure = string(run.Failure)
	}
	if value.SalvagePatch != "" {
		patch, err := readPatch(value.SalvagePatch)
		if err != nil {
			e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
				"run", run.ID, "stage", run.Stage, "path", value.SalvagePatch, "error", err)
		}
		previous.SalvagePatch = patch
	}
	return nil
}

func (e *Engine) readProviderHistory(a *attemptState, run store.Run, previous *agent.PreviousAttempt) error {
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
	if value.SalvagePatch == "" {
		return nil
	}
	patch, err := readPatch(value.SalvagePatch)
	if err != nil {
		e.deps.Logger.Warn("previous salvage patch unavailable", "task", a.task.GoalID+"/"+a.task.ID,
			"run", run.ID, "stage", run.Stage, "path", value.SalvagePatch, "error", err)
	}
	previous.SalvagePatch = patch
	return nil
}

func (e *Engine) operatorAnswer(ctx context.Context, a *attemptState, runID int64) error {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Operator *agent.OperatorAnswer `json:"operator_answer"`
			budgetNote
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return err
		}
		if note.Operator != nil {
			a.packet.Operator = note.Operator
		}
		if note.Grant != nil {
			a.packet.Operator = &agent.OperatorAnswer{Answer: note.Grant.Reason, Question: "budget granted"}
		}
		if note.Action != nil && note.Action.Action == "retry" {
			a.packet.Operator = &agent.OperatorAnswer{Answer: "retry — " + note.Action.Reason}
		}
	}
	return nil
}

func readPatch(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open previous patch: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 200*1024+1))
	if err != nil {
		return "", fmt.Errorf("read previous patch: %w", err)
	}
	if len(data) > 200*1024 {
		return strings.ToValidUTF8(string(data[:200*1024]), "") + "\n[truncated]", nil
	}
	return string(data), nil
}
