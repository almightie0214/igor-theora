package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type maestroJob struct {
	cancel         context.CancelFunc
	done           chan error
	mu             sync.Mutex
	runID          int64 // observation for the rebuild waiting log
	chatID, turnID int64 // populated only by the designer job
}

type maestroCandidate struct {
	task           graph.Task
	blockedRun     store.Run
	runs           []store.Run
	round, counted int
	message        store.Event
	waitingAt      time.Time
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

// MaestroBlockingRun is the run that blocked the Task. Integration gate
// rows are nested inside merge, so a merged_gate_failed gate row yields the
// outer merge of the same attempt and round rather than that later gate row.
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

// TaskHandedOver reports whether a blocked Task was given to a person.
// Closed goals stay with the caller. Only GoalID, ID, Status, and
// BlockedReason are read from task.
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

func (e *Engine) startMaestro(ctx context.Context) error {
	if e.maestro != nil || !e.canStart() {
		return nil
	}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	var candidates []*maestroCandidate
	for _, task := range tasks {
		runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
		if err != nil {
			return err
		}
		c, err := e.maestroTarget(ctx, task, runs)
		if err != nil {
			return err
		}
		if c == nil {
			continue
		}
		candidates = append(candidates, c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.waitingAt.Equal(b.waitingAt) {
			return a.blockedRun.ID < b.blockedRun.ID
		}
		return a.waitingAt.Before(b.waitingAt)
	})
	if len(candidates) == 0 {
		return nil
	}
	c := candidates[0]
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
	// Register before reading the packet's message snapshot. Tell now either
	// lands on a prior row and is included, or lands on this row and remains
	// eligible for the next Maestro run even if it misses this snapshot.
	kind := "automatic"
	if c.message.Seq != 0 {
		kind = "message"
	}
	err = e.deps.Store.RecordMaestroTrigger(ctx, a.runID, kind, c.message.Seq, e.deps.Clock.Now())
	var packet string
	if err == nil {
		packet, err = e.maestroPacket(ctx, c.task, c.runs, c.message.Seq)
	}
	if err != nil {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		cause := err
		if ctx.Err() != nil {
			cause = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
		}
		return errors.Join(err, e.closeStage(writeCtx, a, cause, ""))
	}
	e.deps.Logger.Info("stage started", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "maestro")
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1), runID: a.runID}
	e.maestro = j
	go func() {
		defer cancel()
		j.done <- e.runMaestroMode(workCtx, a, packet, false)
		e.Wake()
	}()
	return nil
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

func (e *Engine) collectMaestro() error {
	if e.maestro == nil {
		return nil
	}
	select {
	case err := <-e.maestro.done:
		e.maestro = nil
		return err
	default:
		return nil
	}
}

func (e *Engine) runMaestroMode(ctx context.Context, a *attemptState, packet string, once bool) error {
	err := e.removeTaskTree(ctx, a.worktree, "")
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	if err == nil {
		spec := e.agentSpec(ctx, a, "maestro")
		spec.Packet, spec.CacheKey = packet, fmt.Sprintf("%s/%s/maestro", a.task.GoalID, a.task.ID)
		spec.Actions = maestroActions{ctx, e, ref(a.task)}
		spec.MaestroOnce = once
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
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, a.runID, "maestro", err)
		e.providerMu.Unlock()
	}
	closeErr := e.closeStage(writeCtx, a, err, "")
	if closeErr != nil {
		return closeErr
	}
	cleanupErr := e.removeTaskTree(writeCtx, a.worktree, "")
	if once {
		return errors.Join(err, cleanupErr)
	}
	return cleanupErr
}

// Startup discards interrupted Maestro reads; no attempt work or budget is
// continued for this role. A blocked Task may have an open Maestro run too.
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
				if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil {
					return err
				}
			}
		}
	}
	return e.removeTaskTree(ctx, filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "maestro"), "")
}
