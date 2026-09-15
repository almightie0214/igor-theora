package studio

import (
	"context"
	"database/sql"
	"errors"
)

type resolvedCall struct {
	planned plannedNativeCall
	receipt ToolResult
	has     bool
}

func (s *Store) consumePlannedTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation string, inspection nativeTurnInspection, authority *ProcessToolAuthority, turn InvocationTurn) (InvocationTurn, error) {
	if inspection.Binding != nil {
		return s.rejectDamagedInvocationTurn(ctx, lane, run, dispatch, invocation, inspection.Binding, turn)
	}
	if inspection.Output != nil {
		turn.Output = inspection.Output
		return turn, s.verifyCorrectionSubmission(ctx, lane, run, dispatch, &turn)
	}
	return s.consumeNativeCalls(ctx, lane, run, dispatch, inspection.Calls, authority, turn)
}

func (s *Store) rejectDamagedInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation string, cause *toolCallError, turn InvocationTurn) (InvocationTurn, error) {
	if err := s.recordResponseProcessing(ctx, lane, run, dispatch, invocation); err != nil {
		return turn, err
	}
	turn.Content = append(turn.Content, InvocationContent{ID: dispatch + "-processing-reject", Kind: "text", Role: "user", Text: malformedBindingGuidance})
	if cause != nil && !cause.Code.Correctable() {
		return turn, &toolWaitError{Reasons: []string{string(cause.Code)}, cause: cause}
	}
	return turn, nil
}

func (s *Store) consumeNativeCalls(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, calls []plannedNativeCall, authority *ProcessToolAuthority, turn InvocationTurn) (InvocationTurn, error) {
	resolved := make([]resolvedCall, len(calls))
	var pending []int
	for i := range calls {
		calls[i].Call.Lane, calls[i].Call.Run = lane, run
		resolved[i].planned = calls[i]
		receipt, err := s.lookupToolReceipt(ctx, run, calls[i].Call)
		if errors.Is(err, sql.ErrNoRows) {
			pending = append(pending, i)
			continue
		}
		if err != nil {
			return turn, err
		}
		if receipt.Status == ToolEffectUnknown {
			return turn, ErrConflict
		}
		resolved[i].receipt, resolved[i].has = receipt, true
	}
	if cause, fields := pendingPreflightCause(calls, pending); cause != nil {
		return s.rejectPendingCalls(ctx, dispatch, resolved, pending, cause, fields, turn)
	}
	if err := s.preflightPendingCalls(ctx, calls, pending, authority); err != nil {
		classified := classifyToolError(err)
		return s.rejectPendingCalls(ctx, dispatch, resolved, pending, classified, classified.Fields, turn)
	}
	for _, index := range pending {
		if err := ctx.Err(); err != nil {
			return turn, err
		}
		call := calls[index].Call
		if err := s.authorizeLiveTool(ctx, call, authority); err != nil {
			classified := classifyToolError(err)
			return s.rejectRemainingCalls(ctx, dispatch, resolved, pending, index, classified, turn)
		}
		result, err := s.consumeToolResult(ctx, run, call, authority)
		if err != nil {
			return turn, err
		}
		if result.Status == ToolEffectUnknown {
			return turn, ErrConflict
		}
		resolved[index].receipt, resolved[index].has = result, true
	}
	return appendResolvedResults(turn, resolved)
}

func pendingPreflightCause(calls []plannedNativeCall, pending []int) (*toolCallError, []ToolFieldIssue) {
	for _, index := range pending {
		if calls[index].Err != nil {
			return calls[index].Err, calls[index].Err.Fields
		}
	}
	return nil, nil
}

func (s *Store) preflightPendingCalls(ctx context.Context, calls []plannedNativeCall, pending []int, authority *ProcessToolAuthority) error {
	for _, index := range pending {
		call := calls[index].Call
		if call.Tool == "process.run" {
			if err := s.preflightProcessTool(ctx, call, authority); err != nil {
				return err
			}
		}
		if _, err := s.authorizeTool(ctx, call); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) authorizeLiveTool(ctx context.Context, call ToolCall, authority *ProcessToolAuthority) error {
	if call.Tool == "process.run" {
		if err := s.preflightProcessTool(ctx, call, authority); err != nil {
			return err
		}
	}
	_, err := s.authorizeTool(ctx, call)
	return err
}

func (s *Store) rejectPendingCalls(ctx context.Context, dispatch string, resolved []resolvedCall, pending []int, cause *toolCallError, fields []ToolFieldIssue, turn InvocationTurn) (InvocationTurn, error) {
	if len(pending) == 0 || cause == nil {
		return appendResolvedResults(turn, resolved)
	}
	first := resolved[pending[0]].planned.Call
	if !cause.Code.Correctable() {
		if err := s.recordResponseProcessing(ctx, first.Lane, first.Run, dispatch, first.Invocation); err != nil {
			return turn, err
		}
		return turn, &toolWaitError{Reasons: []string{string(cause.Code)}, cause: cause}
	}
	for i, index := range pending {
		call := resolved[index].planned.Call
		code, message, causeCall, issue := ToolCodeNotExecuted, cause.Message, first.ID, []ToolFieldIssue(nil)
		if i == 0 {
			code, causeCall, issue = cause.Code, "", fields
		}
		result, err := s.recordToolProcessing(ctx, call, dispatch, processingOutcome(code, call, dispatch, message, causeCall, issue))
		if err != nil {
			return turn, err
		}
		resolved[index].receipt, resolved[index].has = result, true
	}
	return appendResolvedResults(turn, resolved)
}

func (s *Store) rejectRemainingCalls(ctx context.Context, dispatch string, resolved []resolvedCall, pending []int, failed int, cause *toolCallError, turn InvocationTurn) (InvocationTurn, error) {
	remaining := pending[indexOf(pending, failed):]
	return s.rejectPendingCalls(ctx, dispatch, resolved, remaining, cause, cause.Fields, turn)
}

func appendResolvedResults(turn InvocationTurn, resolved []resolvedCall) (InvocationTurn, error) {
	for _, item := range resolved {
		if !item.has {
			continue
		}
		if err := appendInvocationToolResult(&turn, item.planned.Call, item.receipt); err != nil {
			return turn, err
		}
	}
	return turn, nil
}

func indexOf(values []int, want int) int {
	for i, value := range values {
		if value == want {
			return i
		}
	}
	return 0
}
