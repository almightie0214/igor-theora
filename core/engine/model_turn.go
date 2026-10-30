package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func modelChain(role Role) []codex.Target {
	if role.Provider == "" || role.Model == "" {
		return nil
	}
	return append([]codex.Target{{Provider: role.Provider, Model: role.Model, Effort: role.Effort,
		ServiceTier: role.ServiceTier, ContextTokens: role.ContextTokens}}, role.Fallback...)
}

func turnRole(plan store.ModelTurn) (Role, error) {
	var chain []codex.Target
	if err := json.Unmarshal(plan.Chain, &chain); err != nil {
		return Role{}, fmt.Errorf("decode model turn: %w", err)
	}
	if len(chain) == 0 || plan.SelectedIndex < 0 || plan.SelectedIndex >= len(chain) {
		return Role{}, fmt.Errorf("model turn has invalid selection")
	}
	for _, target := range chain {
		if target.Provider == "" || target.Model == "" || target.ContextTokens <= 0 {
			return Role{}, fmt.Errorf("model turn has invalid target")
		}
	}
	i := plan.SelectedIndex
	first := chain[i]
	return Role{Provider: first.Provider, Model: first.Model, Effort: first.Effort,
		ServiceTier: first.ServiceTier, ContextTokens: first.ContextTokens,
		Fallback: append(append([]codex.Target(nil), chain[i+1:]...), chain[:i]...)}, nil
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
	role, err := turnRole(*plan)
	if err == nil {
		a.modelTurn = &role
	}
	return err
}

// Only the apply writer may persist this plan; planning must not create a cycle source.
func (e *Engine) nextModelTurn(ctx context.Context, a *attemptState, source, decision, generation int64) (store.ModelTurn, error) {
	e.settingsMu.Lock()
	s, version := e.settingsLocked(), e.settingsVersion
	e.settingsMu.Unlock()
	role, _, _ := e.attemptRole(a, s, "implementer")
	// A new continue reads current settings, not the previous attempt's frozen plan.
	if a.compare == nil {
		role = s.Roles.Implementer
	}
	chain := modelChain(role)
	plan := store.ModelTurn{SourceRun: source, Attempt: a.task.Attempt + 1, DecisionSeq: decision,
		Generation: generation, SettingsVersion: version, BasisIndex: -1, Reason: "basis_missing"}
	if len(chain) == 0 {
		return plan, fmt.Errorf("model turn requires implementer setup")
	}
	if a.compare != nil {
		plan.Reason = "compare"
	} else {
		basis, err := e.modelTurnBasis(ctx, a, source)
		if err != nil {
			return plan, err
		}
		plan.BasisProvider, plan.BasisModel = basis.Provider, basis.Model
		if basis.Provider != "" && basis.Model != "" {
			plan.Reason = "basis_changed"
		}
		for i, target := range chain {
			if target.Provider == basis.Provider && target.Model == basis.Model {
				plan.BasisIndex, plan.SelectedIndex = i, (i+1)%len(chain)
				plan.Cycle, plan.Reason = i == len(chain)-1, "next"
				break
			}
		}
	}
	var err error
	plan.Chain, err = json.Marshal(chain)
	return plan, err
}

func (e *Engine) modelTurnBasis(ctx context.Context, a *attemptState, source int64) (codex.Target, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return codex.Target{}, err
	}
	var planned, sent codex.Target
	responded := false
	for _, run := range runs {
		if run.ID > source || run.ParentRun != 0 {
			continue
		}
		if run.Stage != "implement" && run.Stage != "prepare" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return codex.Target{}, err
		}
		found, err := readTurnBasis(events, &planned, &sent)
		if err != nil {
			return codex.Target{}, err
		}
		responded = responded || found
	}
	if responded {
		return sent, nil
	}
	return planned, nil
}

func readTurnBasis(events []store.Event, planned, sent *codex.Target) (bool, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return false, err
	}
	found := false
	var request codex.Request
	index := 0
	for _, event := range events {
		switch event.Kind {
		case agent.Note:
			var note struct {
				ModelStart *codex.Target `json:"model_start"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return false, err
			}
			if note.ModelStart != nil {
				*planned = *note.ModelStart
			}
		case agent.ModelRequest:
			request = requests[index]
			index++
		case agent.ModelResponse:
			var response codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &response); err != nil {
				return false, err
			}
			if !request.Refresh && !response.Refresh && !agent.CheckpointRequest(request) {
				*sent = codex.Target{Provider: response.Provider, Model: response.Model}
				found = true
			}
		}
	}
	return found, nil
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
