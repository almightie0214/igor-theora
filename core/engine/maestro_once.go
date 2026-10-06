package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Trigger identifies the Task selected by the parent and the child's failures.
type Trigger struct {
	Task   graph.TaskRef
	Stderr string
	Exits  []int
}

// ErrMaestroResult is a successful terminal decision, not a run failure.
// Callers use errors.As to distinguish it from execution errors. Every terminal
// tool is returned, so the parent need not import agent or inspect the database.
type ErrMaestroResult struct{ Action, Text, Reason string }

func (e *ErrMaestroResult) Error() string { return "maestro decision: " + e.Action }

type engineFailure struct {
	Exits    []int       `json:"exits"`
	Stderr   string      `json:"stderr"`
	OpenRuns []store.Run `json:"open_runs"`
}

// MaestroOnce does not reset Tasks or interrupt the child's evidence. It opens
// exactly one Maestro run, with the same Actions and read-only tree as tick.
func MaestroOnce(ctx context.Context, deps Deps, trigger Trigger) error {
	if err := validateDeps(deps); err != nil {
		return err
	}
	e := New(deps)
	err := e.maestroOnce(ctx, trigger)
	var decision *ErrMaestroResult
	if err != nil && !errors.As(err, &decision) {
		// The parent exits instead of restarting after a failed query. Keep
		// that terminal reason in the existing restart observation fields.
		e.stateRestart(fmt.Sprintf("MaestroOnce failed (%s): %v", failure(err), err))
	}
	return err
}

func (e *Engine) maestroOnce(ctx context.Context, trigger Trigger) error {
	deps := e.deps
	task, err := deps.Store.Task(ctx, trigger.Task)
	if err != nil {
		return err
	}
	runs, err := deps.Store.Runs(ctx, trigger.Task, nil)
	if err != nil {
		return err
	}
	in, err := e.maestroInput(ctx, task, runs)
	if err != nil {
		return err
	}
	evidence, err := e.engineFailure(ctx, trigger)
	if err != nil {
		return err
	}
	base, err := deps.Git.Head(ctx)
	if err != nil {
		return err
	}
	round := 1
	for _, run := range runs {
		if run.Stage == "maestro" {
			round++
		}
	}
	a := &attemptState{task: task, stage: "maestro", round: round, base: base,
		worktree: filepath.Join(deps.ProjectPath, ".theora", "worktrees", "maestro")}
	a.runID, err = deps.Store.StartRun(ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Stage: "maestro", Attempt: task.Attempt,
		Round: round, BaseCommit: base, Worktree: a.worktree, StartedAt: deps.Clock.Now()})
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"engine_failure": evidence})
	if err == nil {
		err = deps.Store.AppendEvent(ctx, a.runID, "note", string(data), deps.Clock.Now())
	}
	if err != nil {
		return errors.Join(err, e.closeStage(context.WithoutCancel(ctx), a, err, ""))
	}
	e.stateMu.Lock()
	e.writeStateLocked()
	e.stateMu.Unlock()
	if err := e.runMaestroMode(ctx, a, engineFailurePacket(in, evidence), true); err != nil {
		return err
	}
	result, ok := a.result.(*agent.MaestroResult)
	if !ok || result == nil {
		return fmt.Errorf("maestro ended without a terminal decision")
	}
	return &ErrMaestroResult{result.Action, result.Text, result.Reason}
}

func (e *Engine) engineFailure(ctx context.Context, trigger Trigger) (engineFailure, error) {
	evidence := engineFailure{Exits: append([]int{}, trigger.Exits...), Stderr: stderrTail(trigger.Stderr), OpenRuns: []store.Run{}}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return evidence, err
	}
	for _, task := range tasks {
		runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
		if err != nil {
			return evidence, err
		}
		evidence.OpenRuns = append(evidence.OpenRuns, runs...)
	}
	sort.Slice(evidence.OpenRuns, func(i, j int) bool { return evidence.OpenRuns[i].ID < evidence.OpenRuns[j].ID })
	return evidence, nil
}

func stderrTail(text string) string {
	start := max(0, len(text)-64*1024)
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}

// Keep the ordinary packet order and contents, replacing only Last failure.
func engineFailurePacket(in agent.MaestroPacketInput, evidence engineFailure) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal\n\n%s\n\n%s\n\nRegistered Goal JSON:\n%s\n", in.GoalTitle, in.GoalSpec, in.GoalJSON)
	fmt.Fprintf(&b, "\n# Task\n\nID: %s\nTitle: %s\n\n%s\n\nstatus: %s\nattempt: %d\nblocked_reason: %s\n", in.TaskID, in.TaskTitle, in.TaskSpec, in.Status, in.Attempt, in.BlockedReason)
	fmt.Fprintf(&b, "\n# History\n\n%s\n", in.History)
	data, _ := json.MarshalIndent(evidence, "", "  ")
	fmt.Fprintf(&b, "\n# Engine failure\n\n%s\n", data)
	if in.Salvage != "" {
		fmt.Fprintf(&b, "\n# Salvage\n\n%s\n", packetPatch(in.Salvage))
	}
	fmt.Fprintf(&b, "\n# Usage\n\n%s\n\n# Operator messages\n\n%s\n\n# Maestro so far\n\n%s\n", in.Usage, in.OperatorMessages, in.MaestroSoFar)
	b.WriteString("\n# Finish\n\n정확히 하나의 종료 tool을 호출한다. 사람의 메시지에는 `reply` 또는 그 메시지가 요구한 동작으로 답한다.\n")
	return b.String()
}

func packetPatch(text string) string {
	const limit = 200 * 1024
	if len(text) <= limit {
		return text
	}
	const marker = "\n[truncated]"
	end := limit - len(marker)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + marker
}
