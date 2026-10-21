package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func retroRef() graph.TaskRef      { return graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask} }
func (e *Engine) retroDir() string { return filepath.Join(e.deps.ProjectPath, ".theora", "retro") }
func (e *Engine) retroTree() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "retro")
}

type retroResult struct {
	Cards   []agent.Card  `json:"cards"`
	Metrics store.Metrics `json:"metrics"`
}

func (e *Engine) retroHistory(ctx context.Context) ([]RetroRun, []store.Run, error) {
	runs, err := e.deps.Store.Runs(ctx, retroRef(), nil)
	if err != nil {
		return nil, nil, err
	}
	var history []RetroRun
	for _, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, nil, err
		}
		var trigger RetroTrigger
		for _, event := range events {
			if event.Kind == "note" {
				var note RetroTrigger
				if json.Unmarshal([]byte(event.Payload), &note) == nil && note.Trigger != "" {
					trigger = note
					break
				}
			}
		}
		history = append(history, RetroRun{Started: run.StartedAt, Finished: run.FinishedAt, Status: run.Status, Trigger: trigger})
	}
	return history, runs, nil
}

func (e *Engine) planRetroWake(ctx context.Context) error {
	s := e.settings()
	var next time.Time
	if s.Roles.Retro.Provider != "" && s.Retro.Every != "off" {
		history, _, err := e.retroHistory(ctx)
		if err != nil {
			return err
		}
		every, at := s.Retro.Every, s.Retro.At
		if every == "" {
			every, at = "1d", "09:00"
		}
		_, next, _ = retroPlan(e.deps.Clock.Now(), history, every, at, time.Local)
		// A due or running slot needs no timer: admission or completion owns it.
		if !next.After(e.deps.Clock.Now()) {
			next = time.Time{}
		}
	}
	if !next.Equal(e.retroWake) {
		if e.retroCancel != nil {
			e.retroCancel()
		}
		e.retroWake, e.retroCancel = next, nil
		if !next.IsZero() {
			e.retroCancel = e.wakeInRun(next.Sub(e.deps.Clock.Now()))
		}
	}
	return nil
}

func (e *Engine) startRetro(ctx context.Context) error {
	s := e.settings()
	if e.retro != nil || s.Roles.Retro.Provider == "" || !e.canStart() || !e.ctl.ancillary() {
		return nil
	}
	trigger, runs, err := e.retroAdmission(ctx, s.Retro)
	if err != nil || trigger == nil {
		return err
	}
	task, err := e.deps.Store.Task(ctx, retroRef())
	if err != nil {
		return err
	}
	base, err := e.goalHead(ctx, "")
	if err != nil {
		return err
	}
	a := &attemptState{task: task, stage: "retro", round: len(runs) + 1, base: base, worktree: e.retroTree()}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", Round: a.round, BaseCommit: base, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	// The note precedes consuming the request, and both precede any model work.
	note := map[string]any{"retro_trigger": trigger.Trigger}
	if !trigger.Slot.IsZero() {
		note["slot"] = trigger.Slot.Format(time.RFC3339)
	}
	data, _ := json.Marshal(note)
	err = e.deps.Store.AppendEvent(ctx, a.runID, "note", string(data), e.deps.Clock.Now())
	if err == nil && trigger.Trigger == "now" {
		err = os.Remove(filepath.Join(e.retroDir(), "run-now"))
	}
	if err != nil {
		finalCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return errors.Join(err, e.closeStage(finalCtx, a, err, ""))
	}
	spec := e.agentSpecWith(ctx, a, "retro", s)
	e.startBackground(ctx, &e.retro, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runRetro(workCtx, a, spec, runs, s.Limits.SharedPaths)
	})
	return nil
}

func (e *Engine) runRetro(ctx context.Context, a *attemptState, spec agent.Spec, runs []store.Run, shared []string) error {
	err := e.removeTaskTree(ctx, a.worktree, "")
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	var metrics store.Metrics
	if err == nil {
		spec.Packet, metrics, err = e.retroPacket(ctx, a.worktree, runs, shared)
	}
	if err == nil {
		values := map[string]float64{}
		for key, m := range metrics.Values {
			values[key] = m.Value
		}
		spec.CheckCards = func(cards []agent.Card) error { return agent.ValidateCards(cards, values) }
		result, runErr := agent.Run(ctx, spec)
		err = runErr
		a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
		if err == nil && result.Cards == nil {
			err = &agent.RunError{Failure: string(graph.NoSubmit)}
		}
		if err == nil {
			a.result = retroResult{Cards: result.Cards.Cards, Metrics: metrics}
		}
	}
	cleanCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	treeErr := e.removeTaskTree(cleanCtx, a.worktree, "")
	cancel()
	err = errors.Join(err, treeErr)
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(ctx.Err(), err)}
	}
	finalCtx, finalCancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finalCancel()
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.RetroGoal+"/"+store.RetroTask, a.runID, "retro", err)
		e.providerMu.Unlock()
	}
	id := a.runID
	if closeErr := e.closeStage(finalCtx, a, err, ""); closeErr != nil {
		return closeErr
	}
	// Save the successful result first. Reset finishes interrupted publication.
	if err == nil {
		return e.writeRetroCards(id, a.result.(retroResult))
	}
	return nil
}

func (e *Engine) resetRetro(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, retroRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status == "running" {
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
		if run.Status == "succeeded" {
			var result retroResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return fmt.Errorf("read retro run %d: %w", run.ID, err)
			}
			if err := e.writeRetroCards(run.ID, result); err != nil {
				return err
			}
		}
	}
	return e.removeTaskTree(ctx, e.retroTree(), "")
}
