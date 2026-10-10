package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/briefer"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func briefRef() graph.TaskRef { return graph.TaskRef{GoalID: store.BriefGoal, ID: store.BriefTask} }

func (e *Engine) briefPacket(ctx context.Context, b store.Briefing) (string, error) {
	in := briefer.PacketInput{Briefing: b, Now: e.deps.Clock.Now()}
	e.stateMu.Lock()
	state, _ := json.Marshal(e.state)
	e.stateMu.Unlock()
	in.State = string(state)
	in.HandedOver = func(ctx context.Context, task graph.Task) (bool, error) {
		return TaskHandedOver(ctx, e.deps.Store, task)
	}
	return briefer.Packet(ctx, e.deps.Store, in)
}

func (e *Engine) startBrief(ctx context.Context) error {
	if e.brief != nil || !e.canStart() {
		return nil
	}
	b, err := e.deps.Store.PendingBriefing(ctx, e.deps.Clock.Now())
	if err != nil || b == nil {
		return err
	}
	task, err := e.deps.Store.Task(ctx, briefRef())
	if err != nil {
		return err
	}
	runs, err := e.deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil {
		return err
	}
	round := 1
	for _, run := range runs {
		if run.Stage == "brief" {
			round++
		}
	}
	a := &attemptState{task: task, stage: "brief", round: round}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", Round: a.round, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1), runID: a.runID}
	e.brief = j
	go func() {
		defer cancel()
		j.done <- e.runBrief(workCtx, a, *b)
		e.Wake()
	}()
	return nil
}

func (e *Engine) collectBrief() error {
	if e.brief == nil {
		return nil
	}
	select {
	case err := <-e.brief.done:
		e.brief = nil
		return err
	default:
		return nil
	}
}

func (e *Engine) runBrief(ctx context.Context, a *attemptState, b store.Briefing) error {
	packet, err := e.briefPacket(ctx, b)
	if err == nil {
		spec := e.agentSpec(ctx, a, "briefer")
		spec.Packet = packet
		spec.CacheKey = fmt.Sprintf("briefing:%d", b.ID)
		spec.Brief = briefer.Actions{Ctx: ctx, Store: e.deps.Store, ID: b.ID, Wake: e.Wake}
		var result agent.Result
		result, err = agent.Run(ctx, spec)
		a.result = result.Maestro
		a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
		if err == nil && result.Maestro == nil {
			err = &agent.RunError{Failure: string(graph.NoSubmit)}
		}
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.BriefGoal+"/"+store.BriefTask, a.runID, "brief", err)
		e.providerMu.Unlock()
	}
	runID := a.runID
	if closeErr := e.closeStage(writeCtx, a, err, ""); closeErr != nil {
		return closeErr
	}
	if err == nil {
		result := a.result.(*agent.MaestroResult)
		return e.deps.Store.AnswerBriefing(writeCtx, b.ID, runID, result.Text, e.deps.Clock.Now())
	}
	switch failure(err) {
	case graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted:
		return nil
	default:
		return e.deps.Store.FailBriefing(writeCtx, b.ID, string(failure(err)))
	}
}

func (e *Engine) resetBrief(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage == "brief" && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return nil
}
