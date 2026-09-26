package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// InvocationTurn is portable ordered history for the next adapter request, or a
// separately validated Role submission. It contains no provider-private material.
type InvocationTurn struct {
	Content []InvocationContent
	Output  *LoopOutput
	Private []InvocationPrivateRef
	Binding InvocationContextBinding
	calls   []ToolCall
}

// ConsumeInvocationTurn reads durable HTTP evidence rather than trusting model text
// or caller-supplied terminal flags. Calls run sequentially through the existing
// broker journal; replay reads completed receipts, while only pending calls pass
// current authority and effect admission immediately before execution.
// Production selection/context composition is intentionally not installed here.
func (s *Store) ConsumeInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (InvocationTurn, error) {
	return s.consumeInvocationTurn(ctx, lane, run, dispatch, nil)
}

func (s *Store) consumeInvocationTurn(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, authority *ToolEffectAuthority) (InvocationTurn, error) {
	var turn InvocationTurn
	binding, common, assembled, err := s.invocationTurnEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return turn, err
	}
	turn.Binding = binding
	private, err := codexContinuationMaterial(common, common.Request.Scope)
	if err != nil {
		return turn, err
	}
	for _, p := range private {
		turn.Private = append(turn.Private, p.Ref)
	}
	if code, recorded, err := s.responseProcessingRecorded(ctx, run, dispatch); err != nil {
		return turn, err
	} else if recorded && code == string(ToolCodeMalformedBinding) {
		turn.Content = []InvocationContent{{ID: dispatch + "-processing-reject", Kind: "text", Role: "user", Text: malformedBindingGuidance}}
		return turn, nil
	}
	if err = ValidateNativeCallMappings(common.Request, assembled, common.Mappings); err != nil {
		return s.rejectDamagedInvocationTurn(ctx, lane, run, dispatch, common.Request.ID, &toolCallError{Code: ToolCodeMalformedBinding, Message: malformedBindingGuidance, cause: err}, turn)
	}
	inspection, err := inspectNativeTurn(common.Request, common.Events)
	if err != nil {
		return turn, err
	}
	if inspection.Binding == nil {
		turn.Content = append(turn.Content, assembled.Content...)
	}
	return s.consumePlannedTurn(ctx, lane, run, dispatch, common.Request.ID, inspection, authority, turn)
}

func (s *Store) invocationTurnEvidence(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (InvocationContextBinding, *OAuthDispatchEvidence, InvocationResult, error) {
	evidence, err := s.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return InvocationContextBinding{}, nil, InvocationResult{}, err
	}
	if retried, err := s.retriedModelCall(ctx, run, dispatch); err != nil {
		return InvocationContextBinding{}, nil, InvocationResult{}, err
	} else if retried {
		return InvocationContextBinding{}, nil, InvocationResult{}, errRecoveredSettledFailure
	}
	if evidence.OAuth == nil || evidence.OAuth.NoDispatch {
		return InvocationContextBinding{}, nil, InvocationResult{}, ErrConflict
	}
	common := evidence.OAuth
	var budgetRaw []byte
	if err = s.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&budgetRaw); err != nil {
		return InvocationContextBinding{}, nil, InvocationResult{}, err
	}
	var budget BudgetSummary
	if err = json.Unmarshal(budgetRaw, &budget); err != nil {
		return InvocationContextBinding{}, nil, InvocationResult{}, err
	}
	if slices.Contains(budget.SettlementUnsettled, dispatch) || slices.Contains(budget.UnsettledEffects, dispatch) {
		return InvocationContextBinding{}, nil, InvocationResult{}, ErrConflict
	}
	_, digest, err := CanonicalInvocationEvidence(common.Request, common.Events)
	if err != nil || digest != common.EvidenceDigest {
		return InvocationContextBinding{}, nil, InvocationResult{}, ErrConflict
	}
	assembled, err := AssembleInvocation(common.Request, common.Events)
	if err != nil || !reflect.DeepEqual(assembled, common.Result) {
		return InvocationContextBinding{}, nil, InvocationResult{}, ErrConflict
	}
	return evidence.Binding, common, assembled, nil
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
	allowed, err := s.composeAdmittedTools(ctx, manifest, false)
	if err != nil {
		return err
	}
	for _, definition := range request.Tools {
		found := false
		conflict := false
		for _, candidate := range allowed {
			if sameNativeDefinition(definition, candidate) {
				found = true
			} else if candidate.Name == definition.Name {
				conflict = true
			}
		}
		if conflict {
			return &toolWaitError{Reasons: []string{string(ToolCodeDefinitionConflict)}, cause: ErrConflict}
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
	return s.composeAdmittedTools(ctx, manifest, true)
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
	if err = s.validateInvocationResponseBinding(ctx, c.Lane, c.Run, evidence); err != nil {
		return InvocationTurn{}, err
	}
	return s.consumeInvocationTurn(ctx, c.Lane, c.Run, id, c.ProcessAuthority)
}

func (s *Store) validateInvocationResponseBinding(ctx context.Context, lane LaneRef, run AgentRunID, evidence DispatchEvidence) error {
	if err := s.validateInvocationContextBinding(ctx, lane, run, evidence.Binding); err == nil {
		return nil
	}
	if evidence.OAuth == nil {
		return ErrConflict
	}
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var headID string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, run).Scan(&headID); err != nil {
			return err
		}
		head, err := loadContextView(ctx, tx, run, headID)
		if err != nil || head.Previous != evidence.Binding.View || head.PagingGeneration != evidence.Binding.PagingGeneration {
			return ErrConflict
		}
		return validateResponseActiveWorkSuccessorTx(ctx, tx, run, head.ID, evidence.OAuth.Result.Content)
	})
}

func validateResponseActiveWorkSuccessorTx(ctx context.Context, tx *sql.Tx, run AgentRunID, head string, content []InvocationContent) error {
	call := ""
	for _, item := range content {
		if item.Call == nil || item.Call.Name != "context.update" {
			continue
		}
		if call != "" {
			return ErrConflict
		}
		call = item.Call.ID
	}
	if call == "" {
		return ErrConflict
	}
	var view string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_active_work_updates WHERE run_id=? AND call_id=?`, run, call).Scan(&view); err != nil || view != head {
		return ErrConflict
	}
	return nil
}

func (s *Store) consumeToolResult(ctx context.Context, run AgentRunID, call ToolCall, authority *ToolEffectAuthority) (ToolResult, error) {
	result, err := s.lookupToolReceipt(ctx, run, call)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.invocationExecutionReady(ctx, LoopCommand{Lane: call.Lane, Run: run}); err != nil {
			return ToolResult{}, err
		}
		return s.dispatchTool(ctx, call, authority)
	}
	return result, err
}
