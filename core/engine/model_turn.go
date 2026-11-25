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
	note := map[string]any{"model_start": chain[0]}
	if a.stage == "implement" && a.runTurn != nil {
		note["run_turn"] = store.RunTurnNote{Entry: a.runTurn.entry, Streak: a.runTurn.streak}
	}
	return e.writeNote(ctx, a.runID, note)
}

type runTurnState struct {
	entry       string
	streak      int
	hasModel    bool
	turn        store.ModelTurn
	sourceRound int
	reason      string
	firstInJob  bool
	headFiles   []string
}

func (e *Engine) prepareRunTurn(ctx context.Context, a *attemptState, settings *Settings) ([]int64, error) {
	if a.turnJudged {
		entry := "fresh"
		if a.conversation != nil {
			entry = "continue"
		}
		if a.runTurn == nil {
			a.runTurn = &runTurnState{}
		}
		a.runTurn.entry, a.runTurn.streak = entry, 0
		a.runTurn.firstInJob, a.runTurn.sourceRound, a.runTurn.reason, a.runTurn.headFiles = false, 0, "", nil
		return nil, nil
	}
	a.turnJudged = true
	all, err := e.deps.Store.ImplementRunTurns(ctx, ref(a.task), a.task.Attempt)
	if err != nil {
		return nil, err
	}
	section := sectionRunTurns(all)
	if len(section) == 0 {
		a.runTurn = &runTurnState{entry: "fresh", firstInJob: true}
		return runTurnReleaseIDs(all), nil
	}
	s := e.settings()
	if settings != nil {
		s = *settings
	}
	state, conv, err := e.judgeRunTurn(ctx, a, section, e.implementChain(a, s))
	if err != nil {
		return nil, err
	}
	a.runTurn = state
	if state.entry == "continue" {
		a.conversation = conv
		return nil, nil
	}
	a.conversation = nil
	return runTurnReleaseIDs(all), nil
}

func sectionRunTurns(all []store.ImplementRunTurn) []store.ImplementRunTurn {
	if len(all) == 0 {
		return nil
	}
	prepareID := all[0].PrepareID
	var section []store.ImplementRunTurn
	for _, r := range all {
		if r.ID > prepareID {
			section = append(section, r)
		}
	}
	for len(section) > 0 && unrecordedRunTurn(section[len(section)-1]) {
		section = section[:len(section)-1]
	}
	return section
}

func unrecordedRunTurn(r store.ImplementRunTurn) bool {
	return r.Status == "interrupted" && r.Turn == nil && r.ModelProvider == "" && r.ModelName == "" && !r.HasRequest && !r.MergeAborted && r.StartTree == ""
}

func (e *Engine) implementChain(a *attemptState, s Settings) []codex.Target {
	if a.compare != nil {
		return modelChain(a.compare.Role)
	}
	return modelChain(agentModel(s, "implementer"))
}

func inModelChain(chain []codex.Target, target codex.Target) bool {
	for _, item := range chain {
		if item.Provider == target.Provider && item.Model == target.Model {
			return true
		}
	}
	return false
}

func (e *Engine) judgeRunTurn(ctx context.Context, a *attemptState, section []store.ImplementRunTurn, chain []codex.Target) (*runTurnState, *agent.Conversation, error) {
	last := section[len(section)-1]
	prevModel, lastEvents, err := e.lastRunModel(ctx, last)
	if err != nil {
		return nil, nil, err
	}
	if (prevModel.Provider != "" || prevModel.Model != "") && !inModelChain(chain, prevModel) {
		return &runTurnState{entry: "fresh", hasModel: true, firstInJob: true}, nil, nil
	}
	prevStreak := 0
	if last.Turn != nil {
		prevStreak = last.Turn.Streak
	}
	if last.MergeAborted {
		return &runTurnState{
			entry:      "fresh",
			streak:     prevStreak,
			hasModel:   prevModel.Provider != "" || prevModel.Model != "",
			turn:       store.ModelTurn{BasisProvider: prevModel.Provider, BasisModel: prevModel.Model, Keep: true},
			firstInJob: true,
		}, nil, nil
	}
	state := e.decideRunTurn(ctx, a, section, last, prevModel, prevStreak)
	if state.entry != "continue" {
		return state, nil, nil
	}
	return e.restoreRunConversation(ctx, section, chain, state, last.ID, lastEvents)
}

func (e *Engine) lastRunModel(ctx context.Context, last store.ImplementRunTurn) (codex.Target, []store.Event, error) {
	if !last.HasRequest {
		return codex.Target{Provider: last.ModelProvider, Model: last.ModelName}, nil, nil
	}
	events, err := e.deps.Store.Events(ctx, last.ID)
	if err != nil {
		return codex.Target{}, nil, err
	}
	basis, _, err := readTurnBasis(events)
	if err != nil {
		return codex.Target{}, nil, err
	}
	return basis, events, nil
}

func (e *Engine) decideRunTurn(ctx context.Context, a *attemptState, section []store.ImplementRunTurn, last store.ImplementRunTurn, prevModel codex.Target, prevStreak int) *runTurnState {
	hasModel := prevModel.Provider != "" || prevModel.Model != ""
	keepTurn := store.ModelTurn{BasisProvider: prevModel.Provider, BasisModel: prevModel.Model, Keep: true}
	state := &runTurnState{
		entry:      "continue",
		streak:     prevStreak,
		hasModel:   hasModel,
		turn:       keepTurn,
		reason:     runTurnReason(last),
		firstInJob: true,
	}
	if last.Status == "succeeded" {
		state.streak = 0
		return state
	}
	if last.Status != "failed" || last.Failure != graph.ProviderUnavailable {
		return state
	}
	nowTree := e.runTree(ctx, a.worktree, a.base)
	if nowTree == "" {
		return state
	}
	if workChanged(section, nowTree) {
		state.streak = 0
		return state
	}
	if prevStreak+1 >= 2 {
		state.streak = 0
		if a.compare != nil {
			state.entry = "fresh"
			return state
		}
		state.entry = "next"
		state.turn = store.ModelTurn{BasisProvider: prevModel.Provider, BasisModel: prevModel.Model, Keep: false}
		return state
	}
	state.entry = "fresh"
	state.streak = prevStreak + 1
	return state
}

func runTurnReason(run store.ImplementRunTurn) string {
	if run.Failure != "" {
		return string(run.Failure)
	}
	return run.Status
}

func workChanged(section []store.ImplementRunTurn, nowTree string) bool {
	for i := len(section) - 1; i >= 0; i-- {
		if section[i].StartTree != "" {
			return nowTree != section[i].StartTree
		}
	}
	return false
}

func (e *Engine) restoreRunConversation(ctx context.Context, section []store.ImplementRunTurn, chain []codex.Target, state *runTurnState, lastID int64, lastEvents []store.Event) (*runTurnState, *agent.Conversation, error) {
	for i := len(section) - 1; i >= 0; i-- {
		r := section[i]
		if !r.HasRequest {
			if r.Turn != nil && (r.Turn.Entry == "fresh" || r.Turn.Entry == "next") {
				return stoppedFreshTurn(r, chain), nil, nil
			}
			continue
		}
		events := lastEvents
		if r.ID != lastID {
			var err error
			events, err = e.deps.Store.Events(ctx, r.ID)
			if err != nil {
				return nil, nil, err
			}
		}
		conv, found, err := conversationFromEvents(events)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			state.entry = "fresh"
			return state, nil, nil
		}
		state.sourceRound = r.Round
		return state, conv, nil
	}
	state.entry = "fresh"
	return state, nil, nil
}

func stoppedFreshTurn(r store.ImplementRunTurn, chain []codex.Target) *runTurnState {
	target := codex.Target{Provider: r.ModelProvider, Model: r.ModelName}
	if (target.Provider != "" || target.Model != "") && !inModelChain(chain, target) {
		return &runTurnState{entry: "fresh", hasModel: true, firstInJob: true}
	}
	return &runTurnState{
		entry:      "fresh",
		streak:     r.Turn.Streak,
		hasModel:   target.Provider != "" || target.Model != "",
		turn:       store.ModelTurn{BasisProvider: target.Provider, BasisModel: target.Model, Keep: true},
		firstInJob: true,
	}
}

func runTurnReleaseIDs(runs []store.ImplementRunTurn) []int64 {
	var ids []int64
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		ids = append(ids, r.ID)
		if r.HasRequest && r.Turn != nil && (r.Turn.Entry == "fresh" || r.Turn.Entry == "next") {
			break
		}
	}
	return ids
}
