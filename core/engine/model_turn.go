package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func modelChain(role Role) []codex.Target {
	if role.Provider == "" || role.Model == "" {
		return nil
	}
	return append([]codex.Target{{Provider: role.Provider, Model: role.Model, Effort: role.Effort,
		ServiceTier: role.ServiceTier, ContextTokens: role.ContextTokens}}, role.Fallback...)
}

func turnRole(role Role, plan store.ModelTurn) Role {
	if plan.BasisProvider == "" && plan.BasisModel == "" {
		return role
	}
	chain := modelChain(role)
	for i, target := range chain {
		if target.Provider != plan.BasisProvider || target.Model != plan.BasisModel {
			continue
		}
		if !plan.Keep {
			if i == len(chain)-1 {
				return role
			}
			i++
		}
		first := chain[i]
		return Role{Provider: first.Provider, Model: first.Model, Effort: first.Effort,
			ServiceTier: first.ServiceTier, ContextTokens: first.ContextTokens,
			Fallback: append(append([]codex.Target(nil), chain[i+1:]...), chain[:i]...)}
	}
	return role
}

func (e *Engine) loadModelTurn(ctx context.Context, a *attemptState) error {
	if a.modelTurn != nil {
		return nil
	}
	plan, err := e.deps.Store.ModelTurn(ctx, ref(a.task), a.task.Attempt)
	if err != nil || plan == nil {
		return err
	}
	previous := a.task.Attempt - 1
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &previous)
	if err != nil {
		return err
	}
	if runByID(runs, plan.SourceRun) == nil {
		return nil
	}
	if plan.Step == 0 {
		plan.Step, plan.Keep = 2, false
	}
	a.modelTurn = plan
	return nil
}

// Only the apply writer may persist this plan.
func (e *Engine) nextModelTurn(ctx context.Context, a *attemptState, source, generation int64) (store.ModelTurn, error) {
	role, _, _ := e.attemptRole(a, e.settings(), "implementer")
	step := 1
	if a.modelTurn != nil {
		step = a.modelTurn.Step + 1
	}
	plan := store.ModelTurn{SourceRun: source, Attempt: a.task.Attempt + 1, Generation: generation, Step: step, Keep: step == 1}
	if len(modelChain(role)) == 0 {
		return plan, fmt.Errorf("model turn requires implementer setup")
	}
	basis, independent, err := e.modelTurnBasis(ctx, a, source)
	if err != nil {
		return plan, err
	}
	plan.BasisProvider, plan.BasisModel = basis.Provider, basis.Model
	if independent && a.modelTurn != nil {
		plan.Keep = a.modelTurn.Keep
	}
	return plan, nil
}

func (e *Engine) modelTurnBasis(ctx context.Context, a *attemptState, source int64) (codex.Target, bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return codex.Target{}, false, err
	}
	var sourceRun, last store.Run
	for _, run := range runs {
		if run.ID == source {
			sourceRun = run
		}
		if run.ID <= source && run.ParentRun == 0 && (run.Stage == "implement" || run.Stage == "prepare") {
			last = run
		}
	}
	if last.ID == 0 {
		if modelIndependentFailure(sourceRun, last, false) {
			return keepTurnBasis(a), true, nil
		}
		return codex.Target{}, false, nil
	}
	events, err := e.deps.Store.Events(ctx, last.ID)
	if err != nil {
		return codex.Target{}, false, err
	}
	basis, sentRequest, err := readTurnBasis(events)
	if err != nil {
		return codex.Target{}, false, err
	}
	if modelIndependentFailure(sourceRun, last, sentRequest) {
		return keepTurnBasis(a), true, nil
	}
	return basis, false, nil
}

func keepTurnBasis(a *attemptState) codex.Target {
	if a.modelTurn == nil {
		return codex.Target{}
	}
	return codex.Target{Provider: a.modelTurn.BasisProvider, Model: a.modelTurn.BasisModel}
}

// modelIndependentFailure reports failures whose outcome does not depend on
// which model in the chain starts first.
func modelIndependentFailure(source, last store.Run, sentRequest bool) bool {
	if source.ID == 0 {
		return false
	}
	if !graph.ConsumesAttempt(source.Failure) {
		return true
	}
	if source.Failure != graph.ContextOverflow {
		return false
	}
	return isGoalSpecSizeResult(source.Result) || (source.ID == last.ID && !sentRequest)
}

func readTurnBasis(events []store.Event) (codex.Target, bool, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return codex.Target{}, false, err
	}
	var planned, sent codex.Target
	found, sentRequest := false, false
	var request codex.Request
	index := 0
	for _, event := range events {
		switch event.Kind {
		case agent.Note:
			var note struct {
				ModelStart *codex.Target `json:"model_start"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return codex.Target{}, false, err
			}
			if note.ModelStart != nil {
				planned = *note.ModelStart
			}
		case agent.ModelRequest:
			request = requests[index]
			index++
			if !request.Refresh && !agent.CheckpointRequest(request) {
				sentRequest = true
			}
		case agent.ModelResponse:
			var response codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &response); err != nil {
				return codex.Target{}, false, err
			}
			if !request.Refresh && !response.Refresh && !agent.CheckpointRequest(request) {
				sent = codex.Target{Provider: response.Provider, Model: response.Model}
				found = true
			}
		}
	}
	if found {
		return sent, sentRequest, nil
	}
	return planned, sentRequest, nil
}

func (e *Engine) modelTurnSettings(ctx context.Context, a *attemptState, stage string) (*Settings, error) {
	if stage == "prepare" || stage == "implement" {
		if err := e.loadModelTurn(ctx, a); err != nil {
			return nil, err
		}
	}
	return e.modelSettings(ctx, stage)
}

func (e *Engine) recordModelStart(ctx context.Context, a *attemptState, settings *Settings) error {
	if a.stage != "prepare" && a.stage != "implement" {
		return nil
	}
	s := e.settings()
	if settings != nil {
		s = *settings
	}
	role, _, _ := e.attemptRole(a, s, "implementer")
	chain := modelChain(role)
	if len(chain) == 0 {
		return nil
	}
	return e.writeNote(ctx, a.runID, map[string]any{"model_start": chain[0]})
}
