package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// InvocationTurn is portable ordered history for the next adapter request, or a
// separately validated Role submission. It contains no provider-private material.
type InvocationTurn struct {
	Content []InvocationContent
	Output  *LoopOutput
	Private []InvocationPrivateRef
}

// ConsumeInvocationTurn reads durable HTTP evidence rather than trusting model text
// or caller-supplied terminal flags. Calls run sequentially through the existing
// broker journal; replay reads receipts, and interrupted effects remain fenced.
// Production selection/context composition is intentionally not installed here.
func (s *Store) ConsumeInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (InvocationTurn, error) {
	return s.consumeInvocationTurn(ctx, lane, run, dispatch, nil)
}

func (s *Store) consumeInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, authority *ProcessToolAuthority) (InvocationTurn, error) {
	var turn InvocationTurn
	common, assembled, err := s.invocationTurnEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return turn, err
	}
	if err = s.authorizeInvocationRequest(ctx, lane, run, common.Request); err != nil {
		return turn, err
	}
	private, err := codexContinuationMaterial(common, common.Request.Scope)
	if err != nil {
		return turn, err
	}
	for _, p := range private {
		turn.Private = append(turn.Private, p.Ref)
	}
	calls, output, err := planNativeTurn(common.Request, common.Events)
	if err != nil {
		return turn, err
	}
	// Preflight every call before any operation, including hidden tools and bounds.
	for i := range calls {
		calls[i].Lane, calls[i].Run = lane, run
		if calls[i].Tool == "process.run" {
			if err = s.preflightProcessTool(ctx, calls[i], authority); err != nil {
				return turn, err
			}
		}
		if _, err = s.authorizeTool(ctx, calls[i]); err != nil {
			return turn, err
		}
	}
	turn.Content = append(turn.Content, assembled.Content...)
	for _, call := range calls {
		if err = ctx.Err(); err != nil {
			return turn, err
		}
		result, err := s.consumeToolResult(ctx, run, call, authority)
		if err != nil {
			return turn, err
		}
		if result.Status == ToolEffectUnknown {
			return turn, ErrConflict
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return turn, err
		}
		receipt := fmt.Sprintf("tool/%s/%x", call.ID, sha256.Sum256(raw))
		output, encoding := toolResultText(result.Output)
		value := InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: result.Status, Output: output, OutputEncoding: encoding, Source: call.ID, EffectReceipt: receipt, Size: uint64(result.Size), Truncated: result.Truncated}
		turn.Content = append(turn.Content, InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &value})
	}
	turn.Output = output
	err = s.verifyCorrectionSubmission(ctx, lane, run, dispatch, &turn)
	return turn, err
}

func (s *Store) invocationTurnEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (*OAuthDispatchEvidence, InvocationResult, error) {
	evidence, err := s.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return nil, InvocationResult{}, err
	}
	if evidence.OAuth == nil || evidence.OAuth.NoDispatch {
		return nil, InvocationResult{}, ErrConflict
	}
	common := evidence.OAuth
	var budgetRaw []byte
	if err = s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&budgetRaw); err != nil {
		return nil, InvocationResult{}, err
	}
	var budget BudgetSummary
	if err = json.Unmarshal(budgetRaw, &budget); err != nil {
		return nil, InvocationResult{}, err
	}
	if slices.Contains(budget.SettlementUnsettled, dispatch) || slices.Contains(budget.UnsettledEffects, dispatch) {
		return nil, InvocationResult{}, ErrConflict
	}
	_, digest, err := CanonicalInvocationEvidence(common.Request, common.Events)
	if err != nil || digest != common.EvidenceDigest {
		return nil, InvocationResult{}, ErrConflict
	}
	assembled, err := AssembleInvocation(common.Request, common.Events)
	if err != nil || !reflect.DeepEqual(assembled, common.Result) {
		return nil, InvocationResult{}, ErrConflict
	}
	if err = ValidateNativeCallMappings(common.Request, assembled, common.Mappings); err != nil {
		return nil, InvocationResult{}, err
	}
	if err = s.invocationEffectFence(ctx, lane, run, assembled); err != nil {
		return nil, InvocationResult{}, err
	}
	return common, assembled, nil
}

func (s *Store) authorizeInvocationRequest(ctx context.Context, lane LaneRef, run AgentRunID, request InvocationRequest) error {
	if request.OutputContract == "token_assessment" {
		return s.transaction(ctx, func(tx *sql.Tx) error {
			return validateTokenRequest(ctx, tx, CodexDispatchCommand{Run: run, Request: request})
		})
	}
	manifest, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return err
	}
	var crew struct {
		Tools []string
		Role  struct{ Output string }
	}
	if err = json.Unmarshal(manifest.Admission.Crew, &crew); err != nil {
		return err
	}
	if request.OutputContract != crew.Role.Output {
		return ErrConflict
	}
	names, err := s.admittedToolNames(ctx, manifest, false)
	if err != nil {
		return err
	}
	allowed := nativeToolDefinitions(names)
	for _, definition := range request.Tools {
		found := false
		for _, candidate := range allowed {
			if sameNativeDefinition(definition, candidate) {
				found = true
			}
		}
		if !found {
			return ErrConflict
		}
	}
	return nil
}

// InvocationTools intersects implemented broker schemas with immutable Crew authority.
// Process dispatch additionally requires current operator authority; Git remains
// an owner operation, never a native model Tool.
func (s *Store) InvocationTools(ctx context.Context, lane LaneRef, run AgentRunID) ([]InvocationToolDefinition, error) {
	manifest, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return nil, err
	}
	names, err := s.admittedToolNames(ctx, manifest, true)
	if err != nil {
		return nil, err
	}
	return nativeToolDefinitions(names), nil
}

// Validate the exact loop request before any Tool effect is consumed or started.
func (s *Store) consumeInvocationResponse(ctx context.Context, c LoopCommand, input InvocationRequest, id string) (InvocationTurn, error) {
	evidence, err := s.DispatchEvidence(ctx, c.Lane, c.Run, id)
	if err != nil {
		return InvocationTurn{}, err
	}
	if evidence.OAuth == nil || !reflect.DeepEqual(evidence.OAuth.Request, input) {
		return InvocationTurn{}, ErrConflict
	}
	return s.consumeInvocationTurn(ctx, c.Lane, c.Run, id, c.ProcessAuthority)
}

func (s *Store) consumeToolResult(ctx context.Context, run AgentRunID, call ToolCall, authority *ProcessToolAuthority) (ToolResult, error) {
	if call.Tool != "process.run" {
		result, err := s.exactFileToolReceipt(ctx, call)
		if errors.Is(err, sql.ErrNoRows) {
			if err := s.invocationExecutionReady(ctx, LoopCommand{Lane: call.Lane, Run: run}); err != nil {
				return ToolResult{}, err
			}
			return s.dispatchTool(ctx, call, authority)
		}
		return result, err
	}
	result, err := s.nativeToolReceipt(ctx, run, call)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.invocationExecutionReady(ctx, LoopCommand{Lane: call.Lane, Run: run}); err != nil {
			return ToolResult{}, err
		}
		return s.dispatchTool(ctx, call, authority)
	}
	return result, err
}
