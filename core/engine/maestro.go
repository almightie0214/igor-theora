package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type maestroCandidate struct {
	task           graph.Task
	blockedRun     store.Run
	runs           []store.Run
	round, counted int
	message        store.Event
	waitingAt      time.Time
	input          *store.BlockedInput
}

func automaticMaestro(task graph.Task, runs []store.Run) *maestroCandidate {
	if task.Status != graph.Blocked || strings.HasPrefix(task.BlockedReason, "closed: ") {
		return nil
	}
	c := &maestroCandidate{task: task, runs: runs, round: 1, blockedRun: MaestroBlockingRun(runs)}
	var succeeded int64
	for _, run := range runs {
		if run.Stage != "maestro" {
			continue
		}
		c.round++
		if run.Status == "succeeded" {
			succeeded = run.ID
		}
	}
	if c.blockedRun.ID == 0 || succeeded > c.blockedRun.ID {
		return nil
	}
	c.waitingAt = c.blockedRun.FinishedAt
	return c
}

// Integration gate rows are nested inside merge, so a merged_gate_failed gate row yields the outer merge of that attempt and round.
func MaestroBlockingRun(runs []store.Run) store.Run {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage == "maestro" || run.Failure == "" {
			continue
		}
		if run.Stage == "gate" && run.Failure == graph.MergedGateFailed {
			for j := i - 1; j >= 0; j-- {
				outer := runs[j]
				if outer.Stage == "merge" && outer.Attempt == run.Attempt && outer.Round == run.Round {
					return outer
				}
			}
		}
		return run
	}
	return store.Run{}
}

// Closed goals stay with the caller; only GoalID, ID, Status and BlockedReason are read from the task.
func TaskHandedOver(ctx context.Context, s *store.Store, task graph.Task) (bool, error) {
	if task.Status != graph.Blocked || strings.HasPrefix(task.BlockedReason, "closed: ") {
		return false, nil
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return false, err
	}
	return s.MaestroHandedOver(ctx, MaestroBlockingRun(runs))
}

func TaskHandover(ctx context.Context, s *store.Store, task graph.Task) (int64, error) {
	if task.Status != graph.Blocked || strings.HasPrefix(task.BlockedReason, "closed: ") {
		return 0, nil
	}
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return 0, err
	}
	return s.MaestroHandover(ctx, MaestroBlockingRun(runs))
}

func (e *Engine) selectMaestro(ctx context.Context) (*maestroCandidate, error) {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return nil, err
	}
	var candidates []*maestroCandidate
	for _, task := range tasks {
		runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
		if err != nil {
			return nil, err
		}
		choice, err := e.attemptChoiceTarget(ctx, task)
		if err != nil {
			if err = e.choiceEntryError(task, err); err != nil {
				return nil, err
			}
			continue
		}
		if choice {
			continue
		}
		c, err := e.maestroTarget(ctx, task, runs)
		if err != nil {
			return nil, err
		}
		if c != nil {
			candidates = append(candidates, c)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return maestroBefore(candidates[i], candidates[j]) })
	if len(candidates) == 0 {
		return nil, nil
	}
	return candidates[0], nil
}

func (e *Engine) attemptChoiceTarget(ctx context.Context, task graph.Task) (bool, error) {
	if task.Status != graph.Blocked || strings.HasPrefix(task.BlockedReason, "closed: ") {
		return false, nil
	}
	entry, err := e.attemptReturnEntry(ctx, task)
	return entry != nil, err
}

func (e *Engine) startMaestro(ctx context.Context) error {
	if e.maestro != nil || !e.canStart() {
		return nil
	}
	c, err := e.selectMaestro(ctx)
	if err != nil || c == nil {
		return err
	}
	base, err := e.goalHead(ctx, c.task.GoalID)
	if err != nil {
		return err
	}
	a := &attemptState{task: c.task, stage: "maestro", round: c.round, base: base,
		worktree: filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "maestro")}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID, Stage: "maestro",
		Attempt: a.task.Attempt, Round: a.round, BaseCommit: base, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	// Register before the packet snapshot so a tell either lands on a prior row or stays eligible for the next Maestro run.
	kind := "automatic"
	if c.message.Seq != 0 {
		kind = "message"
	}
	if c.input != nil {
		err = e.deps.Store.BindBlockedInput(ctx, a.runID, c.input.ID, c.input.BlockingRun, c.input.Reason, e.deps.Clock.Now())
	} else {
		err = e.deps.Store.RecordMaestroTrigger(ctx, a.runID, kind, c.message.Seq, e.deps.Clock.Now())
	}
	var packet string
	if err == nil {
		packet, err = e.maestroPacket(ctx, c.task, c.runs, c.message.Seq)
		if c.input != nil {
			packet += blockedInputPacket(*c.input)
		}
	}
	if err != nil {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if errors.Is(err, store.ErrBlockedInputChanged) || errors.Is(err, store.ErrBlockedInputClaimed) {
			return e.closeStage(writeCtx, a, &agent.RunError{Failure: string(graph.Interrupted), Cause: err}, "")
		}
		cause := err
		if ctx.Err() != nil {
			cause = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
		}
		return errors.Join(err, e.closeStage(writeCtx, a, cause, ""))
	}
	e.deps.Logger.Info("stage started", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "maestro")
	e.startBackground(ctx, &e.maestro, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		var inputID int64
		if c.input != nil {
			inputID = c.input.ID
		}
		return e.runMaestroMode(workCtx, a, packet, inputID)
	})
	return nil
}

func maestroBefore(a, b *maestroCandidate) bool {
	if a.waitingAt.Equal(b.waitingAt) {
		return a.blockedRun.ID < b.blockedRun.ID
	}
	return a.waitingAt.Before(b.waitingAt)
}

func (e *Engine) maestroLimit(ctx context.Context, run store.Run, afterSeq int64) error {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, event := range events {
		var note struct {
			Maestro string `json:"maestro"`
		}
		if event.Seq > afterSeq && event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Maestro == "limit reached" {
			return nil
		}
	}
	return e.deps.Store.AppendEvent(ctx, run.ID, "note", `{"maestro":"limit reached"}`, e.deps.Clock.Now())
}

func (e *Engine) runMaestroMode(ctx context.Context, a *attemptState, packet string, inputID int64) error {
	err := e.removeTaskTree(ctx, a.worktree, "")
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	if err == nil {
		spec := e.agentSpec(ctx, a, "maestro")
		spec.Packet, spec.CacheKey = packet, fmt.Sprintf("%s/%s/maestro", a.task.GoalID, a.task.ID)
		spec.Actions = maestroActions{ctx: ctx, engine: e, task: ref(a.task), runID: a.runID, inputID: inputID}
		if inputID != 0 {
			spec.Without = append(spec.Without, "answer")
		}
		var result agent.Result
		result, err = agent.Run(ctx, spec)
		a.result = result.Maestro
		a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if inputID != 0 {
		err = e.finishBlockedInput(writeCtx, a, inputID, err)
	}
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, a.runID, "maestro", err)
		e.providerMu.Unlock()
	}
	closeErr := e.closeStage(writeCtx, a, err, "")
	if closeErr != nil {
		return closeErr
	}
	return e.removeTaskTree(writeCtx, a.worktree, "")
}

// Startup discards interrupted Maestro reads and continues no attempt work or budget; a blocked Task may still have an open Maestro run.
func (e *Engine) resetMaestro(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		runs, err := e.deps.Store.MaestroRuns(ctx, ref(task))
		if err != nil {
			return err
		}
		for _, run := range runs {
			if run.Status == "running" {
				status, cause := "interrupted", graph.Interrupted
				result, err := e.blockedInputResult(ctx, run)
				if err != nil {
					return err
				}
				if result != nil {
					status, cause = "succeeded", ""
				}
				if err := e.deps.Store.FinishRun(ctx, run.ID, status, cause, run.Result, run.Usage, e.deps.Clock.Now()); err != nil {
					return err
				}
			}
		}
	}
	return e.removeTaskTree(ctx, filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "maestro"), "")
}
