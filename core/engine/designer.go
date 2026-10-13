package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const designTurnTokens = 300000
const designTurnDuration = 30 * time.Minute
const designBudgetLine = "이번 답이 한 턴 상한(300,000 토큰 또는 30분)을 넘어 끊겼습니다. 저장된 초안은 남아 있습니다."

func designRef() graph.TaskRef { return graph.TaskRef{GoalID: store.DesignGoal, ID: store.DesignTask} }
func (e *Engine) designTree() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "designer")
}

func (e *Engine) startDesigner(ctx context.Context) error {
	if e.designer != nil || !e.canStart() {
		return nil
	}
	turn, err := e.deps.Store.PendingDesignTurn(ctx)
	if err != nil || turn == nil {
		return err
	}
	task, err := e.deps.Store.Task(ctx, designRef())
	if err != nil {
		return err
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return err
	}
	round := 1
	for _, run := range runs {
		if run.Stage == "design" {
			round++
		}
	}
	base, err := e.goalHead(ctx, "")
	if err != nil {
		return err
	}
	a := &attemptState{task: task, stage: "design", round: round, base: base, worktree: e.designTree()}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: round, BaseCommit: base, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	if err := e.deps.Store.SetDesignTurnRun(ctx, turn.ID, a.runID); err != nil {
		return err
	}
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1), runID: a.runID}
	e.designer = j
	go func() {
		defer cancel()
		j.done <- e.runDesigner(workCtx, a, *turn)
		e.Wake()
	}()
	return nil
}

func (e *Engine) collectDesigner() error {
	if e.designer == nil {
		return nil
	}
	select {
	case err := <-e.designer.done:
		e.designer = nil
		return err
	default:
		return nil
	}
}

func (e *Engine) designSpec(ctx context.Context, a *attemptState, turn store.DesignTurn, packet string) (agent.Spec, error) {
	spec := e.agentSpec(ctx, a, "designer")
	if turn.Model != "" {
		var model struct {
			Provider, Model, Effort string
			ContextTokens           int `json:"context_tokens"`
		}
		if err := json.Unmarshal([]byte(turn.Model), &model); err != nil {
			return spec, fmt.Errorf("read design turn model: %w", err)
		}
		if model.Provider == "" || model.Model == "" || model.ContextTokens <= 0 {
			return spec, errors.New("design turn model requires provider, model and positive context_tokens")
		}
		spec.ProviderName, spec.Model, spec.Effort = model.Provider, model.Model, model.Effort
		spec.ContextTokens, spec.ServiceTier, spec.Fallback = model.ContextTokens, "", nil
		spec.Limits.MaxInputChars = spec.ContextTokens * 12 / 5
	}
	spec.Packet, spec.CacheKey = packet, fmt.Sprintf("design-chat:%d", turn.ChatID)
	spec.Limits.MaxTotalTokens = min(spec.Limits.MaxTotalTokens, designTurnTokens)
	spec.Limits.MaxRunDuration = min(spec.Limits.MaxRunDuration, designTurnDuration)
	spec.Design = designActions{ctx, e, turn.ChatID}
	return spec, nil
}

func (e *Engine) runDesigner(ctx context.Context, a *attemptState, turn store.DesignTurn) error {
	err := e.removeTaskTree(ctx, a.worktree, "")
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	var spec agent.Spec
	var meta store.DesignTurnMeta
	if err == nil {
		spec, err = e.designSpec(ctx, a, turn, "")
	}
	if err == nil {
		err = e.designContinue(ctx, a, turn, &spec)
	}
	if err == nil {
		result, runErr := agent.Run(ctx, spec)
		meta = store.DesignTurnMeta{AnsweredModel: result.Last.Provider + "/" + result.Last.Model, ContextUsed: int64(result.Last.Input), ContextWindow: int64(spec.ContextTokens)}
		err = runErr
		a.result = result.Maestro
		a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
		if err == nil && result.Maestro == nil {
			err = &agent.RunError{Failure: string(graph.NoSubmit)}
		}
		if err == nil {
			err = e.designReplyProposal(ctx, turn.ChatID, result.Maestro)
		}
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.DesignGoal+"/"+store.DesignTask, a.runID, "design", err)
		e.providerMu.Unlock()
	}
	runID := a.runID
	closeErr := e.closeStage(writeCtx, a, err, "")
	var turnErr error
	if closeErr == nil {
		turnErr = e.finishDesignTurn(writeCtx, turn, runID, a.result, meta, err)
	}
	return errors.Join(closeErr, turnErr, e.removeTaskTree(writeCtx, a.worktree, ""))
}

func (e *Engine) designReplyProposal(ctx context.Context, chat int64, result *agent.MaestroResult) error {
	a := result.DraftAction
	if a == nil {
		return nil
	}
	// Do not publish an unchecked proposal, even if reading the draft fails.
	result.DraftAction = nil
	c, _, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return fmt.Errorf("read draft for proposal: %w", err)
	}
	if len(c.Draft) == 0 || c.Revision != a.Revision || c.DraftID != a.Goal {
		result.Text = "초안 동작 제안이 현재 초안 id·revision과 일치하지 않습니다. 현재 초안을 확인해 새 제안을 요청하세요. 등록·삭제하지 않았습니다."
		return nil
	}
	effect, confirmation := "초안만 비웁니다. 대화와 첨부는 유지됩니다.", fmt.Sprintf("초안삭제 r%d", a.Revision)
	if a.Action == "register" {
		effect = "Goal을 등록하면 main에 설계를 발행한 뒤 Task를 시작합니다. issue 경고가 있으면 issue가 생성될 때까지 Goal은 대기합니다."
		confirmation = fmt.Sprintf("등록 %s r%d", a.Goal, a.Revision)
	}
	result.Text += fmt.Sprintf("\n\n대상: %s (%s), 초안 r%d.\n%s\n이것은 제안이며 아직 등록·삭제하지 않았습니다. 실행하려면 다음 확인 문구를 그대로 입력하세요:\n`%s`", c.DraftTitle, a.Goal, a.Revision, effect, confirmation)
	result.DraftAction = a
	return nil
}

func (e *Engine) finishDesignTurn(ctx context.Context, turn store.DesignTurn, runID int64, result any, meta store.DesignTurnMeta, err error) error {
	if err == nil {
		return e.deps.Store.AnswerDesignTurn(ctx, turn.ID, runID, result.(*agent.MaestroResult).Text, meta, e.deps.Clock.Now())
	}
	kind := failure(err)
	switch kind {
	case graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted:
		return nil
	case graph.BudgetExhausted:
		return e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, designBudgetLine, meta)
	default:
		return e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, fmt.Sprintf("설계자가 답하지 못했습니다 (%s).", kind), meta)
	}
}

func (e *Engine) resetDesigner(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage == "design" && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return e.removeTaskTree(ctx, e.designTree(), "")
}

type designActions struct {
	ctx  context.Context
	e    *Engine
	chat int64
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
	warnings, err := a.e.designWarnings(a.ctx, goal, edges)
	if err != nil {
		return "", err
	}
	revision, err := a.e.deps.Store.SaveDesignDraft(a.ctx, a.chat, card, a.e.deps.Clock.Now())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("saved revision %d: %s tasks %d edges %d%s", revision, goal.ID, len(tasks), len(edges), warnings), nil
}

func (e *Engine) designWarnings(ctx context.Context, goal graph.Goal, edges []graph.Edge) (string, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return "", err
	}
	known := make(map[taskKey]bool)
	warnings := ""
	for _, g := range goals {
		if g.ID == goal.ID {
			warnings += fmt.Sprintf("\nwarning: Goal %s is already registered", goal.ID)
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
