package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const designBudgetLine = "이번 답이 limits의 토큰·시간 한도를 넘어 끊겼습니다. 저장된 초안은 남아 있습니다."

func designRef() graph.TaskRef { return graph.TaskRef{GoalID: store.DesignGoal, ID: store.DesignTask} }

func (e *Engine) startDesigner(ctx context.Context) error {
	if !e.canStart() {
		return nil
	}
	turns, err := e.deps.Store.PendingDesignTurns(ctx)
	if err != nil {
		return err
	}
	for _, turn := range turns {
		if e.designers[turn.ChatID] != nil {
			continue
		}
		if err := e.startDesignTurn(ctx, turn); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) startDesignTurn(ctx context.Context, turn store.DesignTurn) error {
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	var delivery store.DesignDelivery
	for _, d := range deliveries {
		if d.ID == turn.ID {
			delivery, turn = d, d.DesignTurn
		}
	}
	var prior *designContinuation
	if turn.RunID != 0 && turn.Kind != "review" && turn.Kind != "compact" {
		if turn.Error == store.DesignTurnStopped {
			return e.deps.Store.FinishStoppedDesignTurn(ctx, turn.ID, turn.RunID, store.DesignTurnMeta{})
		}
		prior, err = e.designContinuation(ctx, turn.RunID)
		if err != nil {
			return e.deps.Store.FailDesignTurn(ctx, turn.ID, turn.RunID, lang.Text(lang.Current(), assistantInterrupted), store.DesignTurnMeta{})
		}
	}
	a, err := e.openDesignTurn(ctx, turn)
	if err != nil {
		return err
	}
	a.designPrior = prior
	if prior != nil {
		if err := e.continuationNote(ctx, a, turn.RunID); err != nil {
			return err
		}
	}
	if linked, err := e.linkDesigner(ctx, a, delivery); err != nil || !linked {
		return err
	}
	var slot *backgroundJob
	e.startBackground(ctx, &slot, &backgroundJob{runID: a.runID, chatID: turn.ChatID, turnID: turn.ID}, func(workCtx context.Context) error {
		return e.runDesigner(workCtx, a, turn)
	})
	if e.designers == nil {
		e.designers = make(map[int64]*backgroundJob)
	}
	e.designers[turn.ChatID] = slot
	return nil
}

func (e *Engine) openDesignTurn(ctx context.Context, turn store.DesignTurn) (*attemptState, error) {
	task, err := e.deps.Store.Task(ctx, designRef())
	if err != nil {
		return nil, err
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return nil, err
	}
	stage := "design"
	if turn.Kind == "review" {
		stage = "design_review"
	}
	round := 1
	for _, run := range runs {
		if run.Stage == stage {
			round++
		}
	}
	base, err := e.goalHead(ctx, "")
	if err != nil {
		return nil, err
	}
	a := &attemptState{task: task, stage: stage, round: round, base: base}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: stage, Round: round, BaseCommit: base, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (e *Engine) designSpec(ctx context.Context, a *attemptState, turn store.DesignTurn) (agent.Spec, error) {
	spec := e.agentSpec(ctx, a, "designer")
	if turn.Model == "" {
		return spec, errors.New("design turn model snapshot is required")
	}
	var model struct {
		Provider, Model, Effort string
		ContextTokens           int            `json:"context_tokens"`
		ServiceTier             string         `json:"service_tier"`
		Fallback                []codex.Target `json:"fallback"`
	}
	if err := json.Unmarshal([]byte(turn.Model), &model); err != nil {
		return spec, fmt.Errorf("read design turn model: %w", err)
	}
	if model.Provider == "" || model.Model == "" || model.ContextTokens <= 0 {
		return spec, errors.New("design turn model requires provider, model and positive context_tokens")
	}
	spec.ProviderName, spec.Model, spec.Effort = model.Provider, model.Model, model.Effort
	spec.ContextTokens, spec.ServiceTier, spec.Fallback = model.ContextTokens, model.ServiceTier, model.Fallback
	a.designModel = &Role{Provider: spec.ProviderName, Model: spec.Model, Effort: spec.Effort, ServiceTier: spec.ServiceTier, ContextTokens: spec.ContextTokens, Fallback: spec.Fallback}
	spec.Provider = observedProvider{engine: e, task: store.DesignGoal + "/" + store.DesignTask, run: a.runID, stage: a.stage, model: a.designModel}
	spec.CacheKey = fmt.Sprintf("design-chat:%d", turn.ChatID)
	spec.AcceptsChoices = turn.AcceptsChoices && turn.Kind != "review"
	spec.Design = designActions{ctx: ctx, e: e, chat: turn.ChatID, turn: turn.ID}
	spec.ChatBoundary = e.designBoundary(turn.ID)
	if turn.Kind == "compact" {
		return spec, nil
	}
	if err := e.designChatContext(ctx, a, turn, &spec); err != nil {
		return spec, err
	}
	spec.Detect = func(ctx context.Context, text string) (float64, error) { return e.detectAssistant(ctx, a.runID, text) }
	sink := spec.Sink
	spec.Sink = func(kind string, payload json.RawMessage) error {
		var note struct {
			Stream json.RawMessage `json:"design_stream"`
		}
		if kind != agent.Note {
			return sink(kind, payload)
		}
		if err := json.Unmarshal(payload, &note); err != nil {
			return err
		}
		if len(note.Stream) == 0 || string(note.Stream) == "null" {
			return sink(kind, payload)
		}
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return e.deps.Store.AppendEvent(writeCtx, a.runID, kind, string(payload), e.deps.Clock.Now())
	}
	return spec, nil
}

func (e *Engine) runDesigner(ctx context.Context, a *attemptState, turn store.DesignTurn) error {
	meta, err := e.runDesignWork(ctx, a, turn)
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(ctx.Err(), err)}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	if err == nil {
		err = e.deps.Store.SetDesignRunResult(writeCtx, a.runID, a.result, a.usage)
	}
	turnErr := e.finishDesignTurn(writeCtx, turn, a.runID, a.result, meta, err)
	if errors.Is(turnErr, store.ErrDesignSteered) {
		a.result, err = designSteeredResult(), nil
		turnErr = e.deps.Store.SetDesignRunResult(writeCtx, a.runID, a.result, a.usage)
	}
	value, _ := a.result.(*designReviewResult)
	registering := value != nil && value.registering
	cancel()
	// File cleanup must not consume the deadline for recording the final run.
	finalCtx, finalCancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finalCancel()
	stopped, stopErr := e.designStopped(finalCtx, turn.ChatID, turn.ID)
	if stopped {
		turnErr = errors.Join(turnErr, e.deps.Store.FinishStoppedDesignTurn(finalCtx, turn.ID, a.runID, meta))
	}
	if !registering && (stopped || ctx.Err() != nil) {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(context.Canceled, err)}
	}
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.DesignGoal+"/"+store.DesignTask, a.runID, a.stage, err, a.designModel)
		e.providerMu.Unlock()
	}
	return errors.Join(turnErr, stopErr, e.closeStage(finalCtx, a, err, ""))
}

func (e *Engine) runDesignWork(ctx context.Context, a *attemptState, turn store.DesignTurn) (store.DesignTurnMeta, error) {
	if turn.Kind == "review" {
		return e.runDesignReview(ctx, a, turn)
	}
	if turn.Kind == "compact" {
		return e.runChatCompact(ctx, a, turn)
	}
	return e.runDesignAgent(ctx, a, turn)
}

func (e *Engine) runDesignAgent(ctx context.Context, a *attemptState, turn store.DesignTurn) (meta store.DesignTurnMeta, err error) {
	spec, err := e.designSpec(ctx, a, turn)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	spec.MCP, err = e.openDesignMCP(ctx)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	defer func() { err = errors.Join(err, spec.MCP.Close()) }()
	events, err := e.deps.Store.Events(ctx, a.runID)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	spec.Recorded = requestRecords(events)
	result, err := agent.Run(ctx, spec)
	a.result = result.Maestro
	a.usage.Input += result.Usage.Input
	a.usage.Output += result.Usage.Output
	a.usage.CachedInput += result.Usage.CachedInput
	if err == nil && result.Kind == "steered" {
		a.result = designSteeredResult()
		return e.designContext(spec, result), nil
	}
	if err == nil && result.Maestro == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if err == nil {
		_, err = designChoiceResult(turn, result.Maestro)
	}
	meta = e.designContext(spec, result)
	if err == nil {
		meta.Notice, err = e.designReplyProposal(ctx, turn.ChatID, result.Maestro)
	}
	return meta, err
}

// Every chat gets the same policy, memory and packet; mode and folders set the range, and a missing settings key uses defaults.
func (e *Engine) designChatContext(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec) error {
	chat, _, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	cfg, err := config.Load(filepath.Join(e.deps.ProjectPath, ".theora", "config", "theora.json"))
	if err != nil {
		return err
	}
	settings, name := config.DefaultAssistant(), "비서"
	if cfg.Assistant != nil {
		settings, name = cfg.Assistant, cfg.Assistant.Name
	}
	if name == "" {
		name = "비서"
	}
	memory := filepath.Join(e.deps.ProjectPath, ".theora", "assistant", "memory")
	if err := os.MkdirAll(memory, 0700); err != nil {
		return err
	}
	if err := e.pruneAssistantUndo(); err != nil {
		return err
	}
	policy := agent.AssistantPolicy{Mode: chat.Mode, Folders: append(append([]string{}, chat.Folders...), memory)}
	for _, rule := range settings.Rules {
		policy.Rules = append(policy.Rules, agent.AssistantRule{Kind: rule.Kind, Target: append([]string{}, rule.Target...), Outside: rule.Outside, Action: rule.Action})
	}
	spec.DetectThreshold = settings.DetectThreshold
	spec.Assistant = &agent.Assistant{Policy: policy, MemoryDir: memory, UndoDir: assistantUndo(e.deps.ProjectPath, turn.ID), ProjectDir: e.deps.ProjectPath, TmpDir: filepath.Join(e.deps.ProjectPath, ".theora", "assistant", "tmp")}
	e.assistantCallbacks(a.runID, spec.Assistant, turn)
	if a.designPrior != nil {
		spec.Prior, spec.RoundMessage, spec.Continued = a.designPrior.conversation, designRestartMessage, true
		return e.assistantContinuedTaint(ctx, a.runID, spec.Assistant, a.designPrior)
	}
	if _, err := e.compactChat(ctx, a, turn, spec, false); err != nil {
		return err
	}
	if err := e.assistantStartTaint(ctx, a.runID, spec.Assistant, turn.ChatID, turn.ID); err != nil {
		return err
	}
	spec.Packet, spec.Images, err = e.designPacket(ctx, a.runID, turn, *spec, name)
	return err
}

// Each chat turn reads a fresh credential snapshot and owns all its connections.
func (e *Engine) openDesignMCP(ctx context.Context) (*agent.MCPSession, error) {
	if e.deps.openMCP != nil {
		return e.deps.openMCP(ctx)
	}
	dir, err := config.SettingsDir()
	if err != nil {
		return nil, err
	}
	servers, invalid, loadErr := config.LoadMCP(filepath.Join(dir, "mcp.json"))
	if loadErr != nil {
		invalid["file"] = loadErr.Error()
	}
	var entries []agent.MCPServer
	for name, s := range servers {
		entries = append(entries, agent.MCPServer{Name: name, Command: s.Command, Env: s.Env, URL: s.URL, Token: s.Token, Tools: s.Tools})
	}
	session, statuses := agent.OpenMCP(ctx, entries)
	states := make(map[string]agent.MCPServerStatus)
	for _, status := range statuses {
		states[status.Name] = status
	}
	for name, reason := range invalid {
		states[name] = agent.MCPServerStatus{State: "error", Error: reason}
	}
	if err := e.writeDesignMCPStatus(states); err != nil {
		return nil, errors.Join(err, session.Close())
	}
	return session, nil
}

func (e *Engine) writeDesignMCPStatus(states map[string]agent.MCPServerStatus) (err error) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	data, err := json.Marshal(map[string]any{"at": e.deps.Clock.Now(), "servers": states})
	if err != nil {
		return err
	}
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "mcp-status-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "mcp-status.json"))
}

// Last describes the last main response, not a compaction delta or cumulative usage.
func (e *Engine) designContext(spec agent.Spec, result agent.Result) store.DesignTurnMeta {
	last := result.Last
	if last.Provider == "" || last.Model == "" {
		return store.DesignTurnMeta{}
	}
	meta := store.DesignTurnMeta{AnsweredModel: last.Provider + "/" + last.Model, ContextUsed: int64(last.Input)}
	if last.Provider == spec.ProviderName && last.Model == spec.Model {
		meta.ContextWindow = int64(spec.ContextTokens)
		return meta
	}
	// The other target's window is its own saved capability; a hidden or absent entry leaves the built-in table.
	cfg, err := config.Load(filepath.Join(e.deps.ProjectPath, ".theora", "config", "theora.json"))
	if err != nil {
		e.deps.Logger.Warn("design context model windows unavailable", "error", err)
	} else if key := last.Provider + ":" + last.Model; slices.Contains(cfg.Models.Shown, key) {
		if window := cfg.Models.Capabilities[key].ContextTokens; window > 0 {
			meta.ContextWindow = int64(window)
		}
	}
	if meta.ContextWindow == 0 {
		window, _, err := config.ResolveContextTokens("designer", config.Role{Provider: last.Provider, Model: last.Model}, nil)
		if err == nil {
			meta.ContextWindow = int64(window)
		}
	}
	return meta
}

func (e *Engine) designReplyProposal(ctx context.Context, chat int64, result *agent.MaestroResult) (string, error) {
	a := result.DraftAction
	if a == nil {
		return "", nil
	}
	// Do not publish an unchecked proposal, even if reading the draft fails.
	result.DraftAction = nil
	_, turns, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return "", fmt.Errorf("read draft for proposal: %w", err)
	}
	drafts, err := e.deps.Store.DesignDrafts(ctx, chat)
	if err != nil {
		return "", err
	}
	var draft store.DesignDraft
	for _, d := range drafts {
		if d.ID == a.Goal {
			draft = d
		}
	}
	if len(draft.Body) == 0 || draft.Revision != a.Revision {
		return lang.Text(lang.Current(), "초안 동작 제안이 현재 초안 id·revision과 일치하지 않습니다. 현재 초안을 확인해 새 제안을 요청하세요. 등록하지 않았습니다."), nil
	}
	notice, err := e.designProposalNotice(ctx, chat, a)
	if err != nil {
		return "", err
	}
	latest, err := e.designReviewLatest(ctx, turns, 0, a.Goal)
	if err != nil {
		return "", err
	}
	if latest != nil && latest.Revision == a.Revision && latest.Review != nil && latest.Review.Verdict == "changes_requested" {
		return fmt.Sprintf(lang.Text(lang.Current(), "초안 r%d은 이미 리뷰 지적을 받았고 바뀌지 않아 다시 리뷰하지 않습니다. 지적을 고치거나 결정을 알려 주세요."), a.Revision), nil
	}
	result.DraftAction = a
	return notice, nil
}

// Answer inputs carry context, never registration or deletion authority.
func designChoiceResult(turn store.DesignTurn, value *agent.MaestroResult) (json.RawMessage, error) {
	if turn.Kind == "answer" && value.DraftAction != nil && value.DraftAction.Action == "register" {
		return nil, errors.New("a question answer cannot authorize registration")
	}
	if value.Decision == nil {
		return nil, nil
	}
	if !turn.AcceptsChoices || turn.Kind == "review" || value.DraftAction != nil {
		return nil, errors.New("decision requires client capability, a designer turn and no draft action")
	}
	raw, err := json.Marshal(value.Decision)
	if err == nil {
		_, err = agent.ParseDesignChoice(raw)
	}
	return raw, err
}

func (e *Engine) finishDesignTurn(ctx context.Context, turn store.DesignTurn, runID int64, result any, meta store.DesignTurnMeta, err error) error {
	code := lang.Current()
	if err == nil && turn.Kind != "review" {
		meta.Decision, err = designChoiceResult(turn, result.(*agent.MaestroResult))
	}
	var writeErr error
	var quota *codex.ErrQuotaReached
	if errors.As(err, &quota) {
		line, readErr := e.designQuotaText(turn, quota)
		if readErr != nil {
			return readErr
		}
		writeErr = e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, line, meta)
	} else if err == nil {
		writeErr = e.publishDesignTurn(ctx, turn, runID, result, meta)
	} else if turn.Kind == "review" {
		writeErr = e.finishDesignReview(ctx, turn, runID, result, meta, err)
	} else {
		kind := failure(err)
		switch kind {
		case graph.Interrupted:
		case graph.ProviderUnavailable, graph.ProviderRejected:
			if turn.Kind == "revise" {
				writeErr = e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, fmt.Sprintf(lang.Text(code, "설계자가 답하지 못했습니다 (%s)."), kind), meta)
			} else {
				writeErr = e.deps.Store.PauseDesignQueue(ctx, turn.ChatID)
			}
		case graph.BudgetExhausted:
			writeErr = e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, lang.Text(code, designBudgetLine), meta)
		default:
			writeErr = e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, fmt.Sprintf(lang.Text(code, "설계자가 답하지 못했습니다 (%s)."), kind), meta)
		}
	}
	if value, ok := result.(*designReviewResult); ok && value.registering {
		return writeErr // Registration already recorded with a fresh deadline and stop precedence.
	}
	stopped, readErr := e.designStopped(ctx, turn.ChatID, turn.ID)
	if readErr == nil && stopped {
		// The conditional write lost to the stop. Its zero-row error is not a run error.
		return e.deps.Store.FinishStoppedDesignTurn(ctx, turn.ID, runID, meta)
	}
	return errors.Join(writeErr, readErr)
}

func (e *Engine) resetDesigner(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return err
	}
	if err := e.resetDesignRegistrations(ctx, runs); err != nil {
		return err
	}
	for _, run := range runs {
		if (run.Stage == "design" || run.Stage == "design_review") && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return nil
}

type designActions struct {
	ctx        context.Context
	e          *Engine
	chat, turn int64
}

func (a designActions) SaveDraft(design string, raw json.RawMessage) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", err
	}
	if _, exists := fields["design"]; exists {
		return "", &graph.SpecError{Rule: "design", Path: "$.design", Detail: "goal must not contain design"}
	}
	// Validate the original object too, before map encoding could hide duplicate keys.
	if _, _, _, err := graph.ParseGoalSpec(raw); err != nil {
		return "", err
	}
	data, err := json.Marshal(design)
	if err != nil {
		return "", err
	}
	fields["design"] = data
	card, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return "", err
	}
	warnings, err := a.e.designWarnings(a.ctx, a.chat, goal, edges)
	if err != nil {
		return "", err
	}
	revision, err := a.e.deps.Store.SaveDesignTurnDraft(a.ctx, a.chat, a.turn, card, a.e.deps.Clock.Now())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("saved revision %d: %s tasks %d edges %d%s", revision, goal.ID, len(tasks), len(edges), warnings), nil
}

func (e *Engine) designWarnings(ctx context.Context, chat int64, goal graph.Goal, edges []graph.Edge) (string, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return "", err
	}
	known := make(map[taskKey]bool)
	warnings, err := e.designDraftWarnings(ctx, chat, goal.ID)
	if err != nil {
		return "", err
	}
	for _, g := range goals {
		if g.ID == goal.ID {
			if store.DesignGoalUpdatable(goal.ID) {
				warnings += fmt.Sprintf("\nwarning: Goal %s is already registered; registering this draft updates it (omitted Tasks and deps stay)", goal.ID)
			} else {
				warnings += fmt.Sprintf("\nwarning: Goal %s is already registered and cannot be updated by a draft", goal.ID)
			}
		}
		tasks, err := e.deps.Store.Tasks(ctx, g.ID)
		if err != nil {
			return "", err
		}
		for _, task := range tasks {
			known[taskKey{g.ID, task.ID}] = true
		}
	}
	seen := make(map[taskKey]bool)
	for _, edge := range edges {
		r := taskKey{edge.FromGoal, edge.From}
		if edge.FromGoal != goal.ID && !known[r] && !seen[r] {
			warnings += fmt.Sprintf("\nwarning: dependency %s/%s is not registered", r.goal, r.task)
			seen[r] = true
		}
	}
	return warnings, nil
}

func (e *Engine) designQuotaText(turn store.DesignTurn, quota *codex.ErrQuotaReached) (string, error) {
	code := lang.Current()
	role := "designer"
	if turn.Kind == "review" {
		role = "reviewer"
	}
	target := agentModel(e.settings(), role)
	if turn.Kind != "review" && turn.Model != "" {
		if err := json.Unmarshal([]byte(turn.Model), &target); err != nil {
			return "", err
		}
	}
	var reset time.Time
	now := e.deps.Clock.Now()
	for _, window := range quota.Quota.Windows {
		if window.UsedPercent >= 100 && window.ResetsAt.After(now) && (reset.IsZero() || window.ResetsAt.Before(reset)) {
			reset = window.ResetsAt
		}
	}
	clause := ""
	if !reset.IsZero() {
		clause = reset.Local().Format("01-02 15:04") + lang.Text(code, " 리셋 · ")
	}
	return fmt.Sprintf(lang.Text(code, "사용량 부족 · %s / %s · %s한도가 풀리거나 모델을 바꾼 뒤 이어서 보내세요"), target.Provider, target.Model, clause), nil
}

func (e *Engine) designDraftWarnings(ctx context.Context, chat int64, id string) (string, error) {
	warnings := ""
	chats, err := e.deps.Store.DesignChats(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range chats {
		if c.ID == chat {
			continue
		}
		drafts, err := e.deps.Store.DesignDrafts(ctx, c.ID)
		if err != nil {
			return "", err
		}
		for _, draft := range drafts {
			if draft.ID == id {
				warnings += fmt.Sprintf("\nwarning: draft %s exists in chat %d", id, c.ID)
			}
		}
	}
	return warnings, nil
}
