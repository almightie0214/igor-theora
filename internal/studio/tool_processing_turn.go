package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type resolvedCall struct {
	planned  plannedNativeCall
	receipt  ToolResult
	consumed *InvocationContent
	has      bool
	control  bool
}

func (s *Store) consumePlannedTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation string, inspection nativeTurnInspection, authority *ToolEffectAuthority, turn InvocationTurn) (InvocationTurn, error) {
	if inspection.Binding != nil {
		return s.rejectDamagedInvocationTurn(ctx, lane, run, dispatch, invocation, inspection.Binding, turn)
	}
	if inspection.Submission != nil {
		return s.rejectRoleSubmission(ctx, lane, run, dispatch, invocation, inspection.Contract, inspection.Submission, turn)
	}
	if inspection.Output != nil {
		if err := s.validateCorrectionSubmission(ctx, lane, run, inspection.Output); err != nil {
			return s.rejectRoleSubmission(ctx, lane, run, dispatch, invocation, inspection.Output.Contract, err, turn)
		}
		if err := s.validateWorkspaceSubmission(ctx, lane, run, inspection.Output); err != nil {
			var validation *submissionValidationError
			if !errors.As(err, &validation) {
				return turn, err
			}
			return s.rejectRoleSubmission(ctx, lane, run, dispatch, invocation, inspection.Output.Contract, err, turn)
		}
		turn.Output = inspection.Output
		return turn, nil
	}
	return s.consumeNativeCalls(ctx, lane, run, dispatch, inspection.Calls, authority, turn)
}

func (s *Store) rejectDamagedInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation string, cause *toolCallError, turn InvocationTurn) (InvocationTurn, error) {
	if err := s.recordResponseProcessing(ctx, lane, run, dispatch, invocation); err != nil {
		return turn, err
	}
	turn.Content = []InvocationContent{{ID: dispatch + "-processing-reject", Kind: "text", Role: "user", Text: malformedBindingGuidance}}
	if cause != nil && !cause.Code.Correctable() {
		return turn, &toolWaitError{Reasons: []string{string(cause.Code)}, cause: cause}
	}
	return turn, nil
}

func (s *Store) consumeNativeCalls(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, calls []plannedNativeCall, authority *ToolEffectAuthority, turn InvocationTurn) (InvocationTurn, error) {
	resolved := make([]resolvedCall, len(calls))
	var pending []int
	for i := range calls {
		calls[i].Call.Lane, calls[i].Call.Run = lane, run
		calls[i].Call.dispatch = dispatch
		resolved[i].planned = calls[i]
		if calls[i].Call.Tool == "context.update" {
			resolved[i].control = true
			pending = append(pending, i)
			continue
		}
		consumed, err := s.consumedTool(ctx, run, calls[i].Call.Invocation, calls[i].Call.ID)
		if err == nil {
			if err := validateConsumptionCall(consumed, calls[i].Call, dispatch); err != nil {
				return turn, err
			}
			resolved[i].receipt, resolved[i].has, resolved[i].consumed = consumed.Original, true, &consumed.Content
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return turn, err
		}
		receipt, err := s.lookupToolReceipt(ctx, run, calls[i].Call)
		if errors.Is(err, sql.ErrNoRows) {
			pending = append(pending, i)
			continue
		}
		if err != nil {
			return turn, classifyToolError(err)
		}
		if receipt.Status == ToolEffectUnknown {
			consumed, err := s.consumeInterruptedTool(ctx, calls[i].Call, dispatch)
			if err != nil {
				return turn, err
			}
			receipt = consumed.Original
			resolved[i].consumed = &consumed.Content
		}
		resolved[i].receipt, resolved[i].has = receipt, true
	}
	if failed, cause := existingPreflightCause(resolved, dispatch); cause != nil {
		return s.rejectPendingCalls(ctx, dispatch, resolved, pending, failed, cause, turn)
	}
	if failed, cause := pendingPreflightCause(calls, pending); cause != nil {
		return s.rejectPendingCalls(ctx, dispatch, resolved, pending, failed, cause, turn)
	}
	if failed, err := s.preflightPendingCalls(ctx, calls, pending, authority); err != nil {
		return s.finishCallError(ctx, dispatch, resolved, pending, failed, err, turn)
	}
	return s.dispatchPendingCalls(ctx, run, dispatch, pending, authority, resolved, turn)
}

func (s *Store) dispatchPendingCalls(ctx context.Context, run AgentRunID, dispatch string, pending []int, authority *ToolEffectAuthority, resolved []resolvedCall, turn InvocationTurn) (InvocationTurn, error) {
	for _, index := range pending {
		if err := ctx.Err(); err != nil {
			return turn, err
		}
		call := resolved[index].planned.Call
		if call.Tool == "context.update" {
			result, err := s.applyActiveWorkUpdate(ctx, call.Lane, call)
			if err != nil {
				return turn, err
			}
			resolved[index].receipt, resolved[index].has = result, true
			continue
		}
		if err := s.authorizeLiveTool(ctx, call, authority); err != nil {
			return s.finishCallError(ctx, dispatch, resolved, pending[indexOf(pending, index):], index, err, turn)
		}
		result, err := s.consumeToolResult(ctx, run, call, authority)
		if err != nil {
			return s.finishCallError(ctx, dispatch, resolved, pending[indexOf(pending, index):], index, err, turn)
		}
		if result.Status == ToolEffectUnknown {
			consumed, err := s.consumeInterruptedTool(ctx, call, dispatch)
			if err != nil {
				return turn, err
			}
			result = consumed.Original
			resolved[index].consumed = &consumed.Content
		}
		resolved[index].receipt, resolved[index].has = result, true
	}
	return appendResolvedResults(turn, resolved)
}

func pendingPreflightCause(calls []plannedNativeCall, pending []int) (int, *toolCallError) {
	for _, index := range pending {
		if calls[index].Err != nil {
			return index, calls[index].Err
		}
	}
	return -1, nil
}

func existingPreflightCause(resolved []resolvedCall, dispatch string) (int, *toolCallError) {
	failed, cause := -1, (*toolCallError)(nil)
	found := false
	for i, item := range resolved {
		if !item.has {
			continue
		}
		outcome, ok := preflightOutcome(item.receipt, dispatch)
		if !ok {
			continue
		}
		found = true
		if outcome.Code != ToolCodeNotExecuted {
			failed = i
			cause = &toolCallError{Code: outcome.Code, Message: outcome.Message, Fields: outcome.Fields}
		}
	}
	if !found {
		return -1, nil
	}
	if cause == nil {
		cause = &toolCallError{Code: ToolCodeInvalidArgument, Message: string(ToolCodeInvalidArgument)}
	}
	if failed < 0 {
		failed = 0
	}
	return failed, cause
}

func preflightOutcome(result ToolResult, dispatch string) (ToolProcessingResult, bool) {
	var outcome ToolProcessingResult
	if json.Unmarshal(result.Output, &outcome) != nil || outcome.Stage != "preflight" || outcome.Response != dispatch {
		return outcome, false
	}
	return outcome, true
}

func (s *Store) preflightPendingCalls(ctx context.Context, calls []plannedNativeCall, pending []int, authority *ToolEffectAuthority) (int, error) {
	for _, index := range pending {
		if calls[index].Call.Tool == "context.update" {
			continue
		}
		if err := s.authorizeLiveTool(ctx, calls[index].Call, authority); err != nil {
			return index, err
		}
	}
	return -1, nil
}

func (s *Store) authorizeLiveTool(ctx context.Context, call ToolCall, authority *ToolEffectAuthority) error {
	if call.Tool == "process.run" {
		if err := s.preflightProcessTool(ctx, call, authority); err != nil {
			return err
		}
	}
	m, err := s.authorizeTool(ctx, call)
	if err != nil {
		return err
	}
	if err = s.authorizeCurrentTemporaryUse(ctx, m, call.Tool); err != nil {
		return err
	}
	if workspaceMutatingTool(call.Tool) && authority != nil && authority.WorkspaceWriteReady != nil {
		return authority.WorkspaceWriteReady(ctx)
	}
	return nil
}

func (s *Store) finishCallError(ctx context.Context, dispatch string, resolved []resolvedCall, pending []int, failed int, err error, turn InvocationTurn) (InvocationTurn, error) {
	return s.rejectPendingCalls(ctx, dispatch, resolved, pending, failed, classifyToolError(err), turn)
}

func (s *Store) rejectPendingCalls(ctx context.Context, dispatch string, resolved []resolvedCall, pending []int, failed int, cause *toolCallError, turn InvocationTurn) (InvocationTurn, error) {
	if cause == nil || len(pending) == 0 {
		return appendResolvedResults(turn, resolved)
	}
	if cause.Code == ToolCodeInvestigationRequired {
		return turn, cause
	}
	if !cause.Code.Correctable() {
		return turn, &toolWaitError{Reasons: []string{string(cause.Code)}, cause: cause}
	}
	if failed < 0 || failed >= len(resolved) {
		failed = pending[0]
	}
	causeID := resolved[failed].planned.Call.ID
	var writes []processingWrite
	for _, index := range pending {
		call := resolved[index].planned.Call
		code, message, causeCall, fields := ToolCodeNotExecuted, cause.Message, causeID, []ToolFieldIssue(nil)
		if index == failed {
			code, causeCall, fields = cause.Code, "", cause.Fields
		}
		writes = append(writes, processingWrite{Call: call, Outcome: processingOutcome(code, call, dispatch, message, causeCall, fields)})
	}
	results, err := s.recordToolProcessingBatch(ctx, dispatch, writes)
	if err != nil {
		return turn, err
	}
	for i, index := range pending {
		resolved[index].receipt, resolved[index].has = results[i], true
	}
	return appendResolvedResults(turn, resolved)
}

func appendResolvedResults(turn InvocationTurn, resolved []resolvedCall) (InvocationTurn, error) {
	for _, item := range resolved {
		if !item.has {
			continue
		}
		if item.control {
			if err := appendRuntimeControlResult(&turn, item.planned.Call, item.receipt); err != nil {
				return turn, err
			}
			continue
		}
		turn.calls = append(turn.calls, item.planned.Call)
		if item.consumed != nil {
			turn.Content = append(turn.Content, *item.consumed)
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
