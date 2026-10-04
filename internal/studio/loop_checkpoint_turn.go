package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

// Historical authentication is limited to restoring a completed checkpoint.
// It grants no authority to consume a fresh response or dispatch a pending Tool.
func (s *Store) completedCheckpointTurn(ctx context.Context, c LoopCommand, id string, views map[string]InvocationContextBinding) (InvocationTurn, bool, error) {
	evidence, assembled, content, err := s.checkpointResponse(ctx, c, id, views)
	if errors.Is(err, sql.ErrNoRows) && evidence.Invocation == nil {
		return InvocationTurn{}, false, nil
	}
	if err != nil || !content {
		return InvocationTurn{}, err == nil, err
	}
	return s.readCompletedCheckpointTurn(ctx, c, id, evidence.Binding, evidence.Invocation, assembled)
}

// Both completed checkpoints and stopped suffixes interpret the same immutable
// response/retry records. A settled retry counts as an invocation but carries no
// content or Tool authority, including when a late response subsequently arrived.
func (s *Store) checkpointResponse(ctx context.Context, c LoopCommand, id string, views map[string]InvocationContextBinding) (DispatchEvidence, InvocationResult, bool, error) {
	evidence, present, err := s.dispatchEvidence(ctx, c.Lane, c.Run, id)
	if err != nil {
		return evidence, InvocationResult{}, false, err
	}
	if evidence.Invocation == nil {
		return evidence, InvocationResult{}, false, ErrConflict
	}
	if retried, err := s.retriedModelCall(ctx, c.Run, id); err != nil {
		return evidence, InvocationResult{}, false, err
	} else if retried {
		err := s.transaction(ctx, func(tx *sql.Tx) error { return validateInvocationReservationTx(ctx, tx, c.Run, evidence) })
		return evidence, InvocationResult{}, false, err
	}
	if !present {
		return evidence, InvocationResult{}, false, ErrConflict
	}
	if err := s.authenticateCheckpointResponse(ctx, c, evidence); err != nil {
		return evidence, InvocationResult{}, false, err
	}
	if evidence.Invocation.NoDispatch {
		return evidence, InvocationResult{}, false, nil
	}
	binding, found := views[evidence.Binding.View]
	if !found || binding != evidence.Binding {
		return evidence, InvocationResult{}, false, ErrConflict
	}
	_, _, assembled, err := s.validateInvocationTurnEvidence(ctx, c.Run, evidence)
	return evidence, assembled, err == nil, err
}

func (s *Store) readCompletedCheckpointTurn(ctx context.Context, c LoopCommand, id string, binding InvocationContextBinding, common *InvocationDispatchEvidence, assembled InvocationResult) (InvocationTurn, bool, error) {
	turn := InvocationTurn{Binding: binding, Content: assembled.Content}
	if code, found, err := s.responseProcessingRecorded(ctx, c.Run, id); err != nil {
		return turn, false, err
	} else if found && code == string(ToolCodeMalformedBinding) {
		return s.completedCheckpointCorrection(ctx, c, id, common.Request, nativeTurnInspection{Binding: &toolCallError{}}, turn)
	}
	if err := ValidateNativeCallMappings(common.Request, assembled, common.Mappings); err != nil {
		return turn, false, ErrConflict
	}
	inspection, err := inspectNativeTurn(common.Request, common.Events)
	if err != nil {
		return turn, false, err
	}
	if inspection.Binding != nil || inspection.Submission != nil {
		return s.completedCheckpointCorrection(ctx, c, id, common.Request, inspection, turn)
	}
	if inspection.Output != nil {
		return s.completedCheckpointOutput(ctx, c, id, common.Request, inspection.Output, turn)
	}
	resolved := make([]resolvedCall, len(inspection.Calls))
	for i, planned := range inspection.Calls {
		planned.Call.Lane, planned.Call.Run, planned.Call.dispatch = c.Lane, c.Run, id
		resolved[i], err = s.completedCheckpointCall(ctx, planned)
		if err != nil {
			return turn, false, err
		}
	}
	turn, err = appendResolvedResults(turn, resolved)
	return turn, true, err
}

func (s *Store) authenticateCheckpointResponse(ctx context.Context, c LoopCommand, evidence DispatchEvidence) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var intent, response, digest []byte
		if err := tx.QueryRowContext(ctx, `SELECT i.evidence,r.evidence,r.digest FROM studio_http_intents i JOIN studio_http_responses r USING(dispatch) WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND i.dispatch=? AND r.kind='response'`, c.Run, evidence.Dispatch).Scan(&intent, &response, &digest); err != nil {
			return err
		}
		var original DispatchEvidence
		if !bytes.Equal(responseDigest(response), digest) || json.Unmarshal(intent, &original) != nil || original.Invocation == nil {
			return ErrConflict
		}
		if original.Operation != evidence.Operation || original.Binding != evidence.Binding || original.RequestDigest != evidence.RequestDigest || !reflect.DeepEqual(original.Invocation.Request, evidence.Invocation.Request) {
			return ErrConflict
		}
		return validateInvocationReservationTx(ctx, tx, c.Run, evidence)
	})
}

func (s *Store) completedCheckpointCall(ctx context.Context, planned plannedNativeCall) (resolvedCall, error) {
	call := planned.Call
	resolved := resolvedCall{planned: planned, has: true, control: call.Tool == "context.update"}
	if resolved.control {
		raw, _ := json.Marshal(call)
		receipt, found, err := s.activeWorkReplay(ctx, call.Lane, call, sha256.Sum256(raw))
		resolved.receipt = receipt
		if !found || err != nil {
			return resolved, errors.Join(ErrConflict, err)
		}
		return resolved, nil
	}
	consumed, err := s.consumedTool(ctx, call.Run, call.Invocation, call.ID)
	if err == nil {
		resolved.receipt, resolved.consumed = consumed.Original, &consumed.Content
		return resolved, validateConsumptionCall(consumed, call, call.dispatch)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return resolved, err
	}
	resolved.receipt, err = s.lookupToolReceipt(ctx, call.Run, call)
	if err != nil || resolved.receipt.Status == ToolEffectUnknown {
		return resolved, errors.Join(ErrConflict, err)
	}
	return resolved, nil
}

func (s *Store) completedCheckpointCorrection(ctx context.Context, c LoopCommand, id string, request InvocationRequest, inspection nativeTurnInspection, turn InvocationTurn) (InvocationTurn, bool, error) {
	if inspection.Binding != nil {
		code, found, err := s.responseProcessingRecorded(ctx, c.Run, id)
		if err != nil || !found || code != string(ToolCodeMalformedBinding) {
			return turn, false, errors.Join(ErrConflict, err)
		}
		turn.Content = []InvocationContent{{ID: id + "-processing-reject", Kind: "text", Role: "user", Text: malformedBindingGuidance}}
		return turn, true, nil
	}
	result, found, err := s.checkpointSubmissionProcessing(ctx, c, id, request)
	if err != nil {
		return turn, false, errors.Join(ErrConflict, err)
	}
	if !found {
		turn, err = s.rejectRoleSubmission(ctx, c.Lane, c.Run, id, request.ID, request.OutputContract, inspection.Submission, turn)
		return turn, err == nil, err
	}
	appendSubmissionCorrection(&turn, id, result)
	return turn, true, nil
}

func (s *Store) completedCheckpointOutput(ctx context.Context, c LoopCommand, id string, request InvocationRequest, output *LoopOutput, turn InvocationTurn) (InvocationTurn, bool, error) {
	result, found, err := s.checkpointSubmissionProcessing(ctx, c, id, request)
	if err != nil {
		return turn, false, err
	}
	if found {
		appendSubmissionCorrection(&turn, id, result)
		return turn, true, nil
	}
	if err := s.validateCorrectionSubmission(ctx, c.Lane, c.Run, output); err != nil {
		return turn, false, err
	}
	if err := s.validateWorkspaceSubmission(ctx, c.Lane, c.Run, output); err != nil {
		var validation *submissionValidationError
		if !errors.As(err, &validation) {
			return turn, false, err
		}
		turn, err := s.rejectRoleSubmission(ctx, c.Lane, c.Run, id, request.ID, request.OutputContract, err, turn)
		return turn, err == nil, err
	}
	turn.Output = output
	return turn, true, nil
}

func (s *Store) checkpointSubmissionProcessing(ctx context.Context, c LoopCommand, id string, request InvocationRequest) (SubmissionProcessingResult, bool, error) {
	var result SubmissionProcessingResult
	var found bool
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		digest, err := loadSubmissionResponseDigest(ctx, tx, c.Run, id)
		if err != nil {
			return err
		}
		found, err = loadSubmissionProcessingTx(ctx, tx, id, request.ID, request.OutputContract, "studio-response:"+id+"/response", digest, &result)
		return err
	})
	return result, found, err
}
