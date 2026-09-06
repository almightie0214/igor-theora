package studio

import (
	"context"
	"encoding/json"
	"fmt"
)

// LoopCommand is trusted NodeRun composition input. Context is rebuilt from the
// immutable manifest; callers cannot replace Role authority or provider routes.
type LoopCommand struct {
	CodexComposition    bool   `json:",omitempty"`
	NativeRequestDigest string `json:",omitempty"`
	Lane                LaneRef
	Run                 AgentRunID
	MaxOutputTokens     int
	Progress            ProgressPolicy
}

type AgentExecutor struct {
	store        *Store
	http         *HTTPExecutor
	reservations ReservationPort
}

func NewAgentExecutor(s *Store, http *HTTPExecutor, reservations ReservationPort) *AgentExecutor {
	return &AgentExecutor{s, http, reservations}
}

// Execute runs without holding the Store writer lock over HTTP or workspace I/O.
// The durable per-Run fence also rejects concurrent executors in other processes.
// Interruptions require Flow reconciliation/new admission, never blind loop replay.
func (e *AgentExecutor) Execute(ctx context.Context, c LoopCommand) (r LoopResult, err error) {
	if c.CodexComposition {
		return r, ErrConflict
	}
	if e.http == nil || e.http.store != e.store || c.Progress.Revision == "" || c.Progress.WindowSteps == 0 || c.Progress.WindowSteps > 1<<32 {
		return r, ErrUnavailable
	}
	m, route, _, err := e.store.selectionMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return r, err
	}
	if m.Admission.Origin.Kind != OriginNodeRun {
		return r, ErrConflict
	}
	var crew struct{ Profile struct{ Output string } }
	if err = json.Unmarshal(m.Admission.Crew, &crew); err != nil {
		return r, err
	}
	var fresh bool
	r, fresh, err = e.store.beginLoop(ctx, c)
	if err != nil || !fresh {
		return
	}
	budget := newLoopBudget(*r.Budget)
	ctx, cancelBudget := budget.executionContext(ctx)
	defer cancelBudget()
	r = LoopResult{Run: c.Run, ManifestDigest: m.Digest, ContextView: m.Admission.ContextView, Outcome: "interrupted"}
	defer func() {
		if saveErr := e.finishBudget(ctx, c, &r, budget); saveErr != nil {
			err = saveErr
		}
	}()
	view, err := e.store.ComposeContext(ctx, ContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "Agent Run admitted", RemainingWork: "execute admitted NodeRun", Input: ChatInput{Model: route.Model, MaxOutputTokens: c.MaxOutputTokens}, Recent: []ChatMessage{{Role: "system", Content: LoopProtocol}}})
	if err != nil {
		return r, err
	}
	r.ContextView = view.ID
	if view.State != "ready" {
		r.Outcome = view.Reason
		return r, nil
	}
	err = e.runLoop(ctx, c, crew.Profile.Output, view.Input, &r, budget)
	return
}

func (e *AgentExecutor) runLoop(ctx context.Context, c LoopCommand, contract string, input ChatInput, r *LoopResult, budget *loopBudget) (err error) {
	p := newProgressTracker(c.Progress, r.ContextView)
	defer func() {
		if checkpointErr := e.finalBudgetCheckpoint(ctx, c, p, r, &input); checkpointErr != nil {
			budget.summary.SettlementUnsettled = append(budget.summary.SettlementUnsettled, "checkpoint")
			err = checkpointErr
		}
	}()
	for step := uint64(1); ; step++ {
		if err := ctx.Err(); err != nil {
			r.Outcome = "cancelled"
			return err
		}
		if reason := budget.stop(input); reason != "" {
			budget.exhaust(r, reason)
			return nil
		}
		invocation := fmt.Sprintf("%s-inv-%d", c.Run, step)
		dispatch := fmt.Sprintf("%s-http-%d", c.Run, step)
		selection, reservation, err := e.selectBudgetCall(ctx, c, invocation, dispatch, input, r)
		if err != nil {
			return err
		}
		if reservation.ReservationID == "" {
			r.Outcome = "capacity_wait"
			return nil
		}
		r.Dispatches = append(r.Dispatches, dispatch)
		budget.summary.Steps++
		budget.summary.Unsettled = append(budget.summary.Unsettled, dispatch)
		if err := e.store.recordBudget(ctx, c.Run, budget.summary); err != nil {
			return err
		}
		evidence, err := e.http.Dispatch(ctx, DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selection.ID, Input: input})
		if budget.afterDispatch(evidence, err, r) {
			return err
		}
		action, err := decodeLoopAction(evidence.Output.Text, contract)
		if err != nil {
			r.Outcome = "invalid_output"
			return err
		}
		p.checkpoint.Signal = "no_new_material"
		if action.Progress != nil {
			raw, _ := json.Marshal(action.Progress)
			p.checkpoint.Report = string(raw)
		}
		if action.Output != nil {
			if err := e.checkpointLoop(ctx, c, invocation, p, r, &input); err != nil {
				return err
			}
			r.Outcome = "completed"
			r.Output = action.Output
			return nil
		}
		input.Messages = append(input.Messages, ChatMessage{Role: "assistant", Content: evidence.Output.Text})
		message, err := e.applyBudgetTool(ctx, c, invocation, action.Tool, r, p, budget)
		if err != nil {
			return err
		}
		input.Messages = append(input.Messages, message)
		if err := e.checkpointLoop(ctx, c, invocation, p, r, &input); err != nil {
			return err
		}
		if r.Progress.Action == "suspend" {
			r.Outcome = "no_progress"
			return nil
		}
	}
}

func (e *AgentExecutor) applyLoopTool(ctx context.Context, c LoopCommand, invocation string, tool *LoopTool, r *LoopResult, p *progressTracker) (ChatMessage, error) {
	if err := ctx.Err(); err != nil {
		r.Outcome = "cancelled"
		return ChatMessage{}, err
	}
	call := invocation + "-tool"
	result, err := e.store.DispatchTool(ctx, ToolCall{Lane: c.Lane, Run: c.Run, Invocation: invocation, ID: call, Tool: tool.Name, Path: tool.Path, Content: []byte(tool.Content), Source: tool.Source, Offset: tool.Offset, Limit: tool.Limit})
	r.Calls = append(r.Calls, call)
	if err != nil {
		r.Outcome = "tool_denied"
		return ChatMessage{}, err
	}
	if result.Status == ToolEffectUnknown {
		r.Outcome = string(EffectUnknown)
		return ChatMessage{}, ErrConflict
	}
	p.observe(tool, result)
	return e.store.ToolContextMessage(ctx, c.Lane, c.Run, call, 1024)
}

func (e *AgentExecutor) selectBudgetCall(ctx context.Context, c LoopCommand, invocation, dispatch string, input ChatInput, r *LoopResult) (SelectionReceipt, ReservationResult, error) {
	if _, err := EncodeChat(input); err != nil {
		r.Outcome = string(ContextCapacityExceeded)
		return SelectionReceipt{}, ReservationResult{}, err
	}
	return e.store.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: invocation, Dispatch: dispatch}, e.reservations)
}
