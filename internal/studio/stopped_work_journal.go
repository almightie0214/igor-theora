package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Existing checkpoint authentication validates the completed prefix. The suffix
// is read from the same invocation/selection journals without dispatching it.
func (s *Store) stoppedWorkJournal(ctx context.Context, m RunManifest, c LoopCommand) (LoopResult, []ToolCall, error) {
	r := LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "waiting", WaitReasons: []string{"tool_interrupted"}}
	c.Claim, c.cursor = nil, nil // Read authentication only; write authority is the outer owner guard and CAS.
	checkpoint, _, exists, err := s.latestLoopProgress(ctx, c.Run)
	if err != nil {
		return r, nil, err
	}
	views, _, err := s.checkpointContextAncestry(ctx, c, checkpoint.ContextView)
	if err != nil {
		return r, nil, err
	}
	suffix, err := s.stoppedWorkerDispatches(ctx, m.ID)
	if err != nil {
		return r, nil, err
	}
	var interrupted []ToolCall
	checkpointSeen := !exists
	for _, dispatch := range suffix {
		calls, all, binding, err := s.stoppedResponseCalls(ctx, c, dispatch, views)
		if err != nil {
			return r, nil, err
		}
		interrupted = append(interrupted, calls...)
		r.Dispatches = append(r.Dispatches, dispatch)
		r.Calls = append(r.Calls, all...)
		if exists && dispatch == checkpoint.Invocation+"-http" {
			if err := validateCheckpointHistory(checkpoint, r.Dispatches, r.Calls, InvocationTurn{Binding: binding}); err != nil {
				return r, nil, err
			}
			checkpointSeen = true
		}
		if binding.View != "" {
			r.ContextView, r.ContextBinding = binding.View, binding
		}
	}
	if len(interrupted) == 0 || !checkpointSeen {
		return r, nil, ErrConflict
	}
	r.InvocationOrdinal = uint64(len(r.Dispatches))
	return r, interrupted, nil
}

func (s *Store) stoppedResponseCalls(ctx context.Context, c LoopCommand, dispatch string, views map[string]InvocationContextBinding) ([]ToolCall, []string, InvocationContextBinding, error) {
	evidence, present, err := s.dispatchEvidence(ctx, c.Lane, c.Run, dispatch)
	if err != nil || !present || evidence.Invocation == nil {
		return nil, nil, evidence.Binding, errors.Join(ErrConflict, err)
	}
	if err = s.authenticateCheckpointResponse(ctx, c, evidence); err != nil {
		return nil, nil, evidence.Binding, err
	}
	if evidence.Invocation.NoDispatch {
		return nil, nil, evidence.Binding, nil
	}
	if binding, ok := views[evidence.Binding.View]; !ok || binding != evidence.Binding {
		return nil, nil, evidence.Binding, ErrConflict
	}
	binding, common, assembled, err := s.validateInvocationTurnEvidence(ctx, c.Run, evidence)
	if err != nil {
		return nil, nil, binding, err
	}
	if err = ValidateNativeCallMappings(common.Request, assembled, common.Mappings); err != nil {
		return nil, nil, binding, err
	}
	inspection, err := inspectNativeTurn(common.Request, common.Events)
	if err != nil {
		return nil, nil, binding, errors.Join(ErrConflict, err)
	}
	if corrected, err := s.stoppedResponseCorrection(ctx, c, dispatch, common.Request, inspection); corrected || err != nil {
		return nil, nil, binding, err
	}
	interrupted, all, err := s.stoppedResolvedCalls(ctx, c, dispatch, inspection.Calls)
	return interrupted, all, binding, err
}

func (s *Store) stoppedResolvedCalls(ctx context.Context, c LoopCommand, dispatch string, plannedCalls []plannedNativeCall) ([]ToolCall, []string, error) {
	var interrupted []ToolCall
	var all []string
	for _, planned := range plannedCalls {
		planned.Call.Lane, planned.Call.Run, planned.Call.dispatch = c.Lane, c.Run, dispatch
		call := planned.Call
		all = append(all, call.ID)
		resolved, err := s.completedCheckpointCall(ctx, planned)
		if err == nil && resolved.receipt.Status != ToolEffectUnknown {
			continue
		}
		if call.Tool != "process.run" {
			return nil, nil, errors.Join(ErrConflict, err)
		}
		var original ToolResult
		err = s.transaction(ctx, func(tx *sql.Tx) error {
			kind, raw, err := consumptionSourceTx(ctx, tx, call)
			if err != nil || kind != "process" {
				return errors.Join(ErrConflict, err)
			}
			original, err = consumptionOriginal(kind, raw)
			return err
		})
		if err != nil || original.Status != ToolEffectUnknown {
			return nil, nil, errors.Join(ErrConflict, err)
		}
		interrupted = append(interrupted, call)
	}
	return interrupted, all, nil
}

func (s *Store) stoppedWorkerDispatches(ctx context.Context, run AgentRunID) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT dispatch,evidence FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=? ORDER BY rowid`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var dispatch string
		var raw []byte
		if err := rows.Scan(&dispatch, &raw); err != nil {
			return nil, err
		}
		var evidence DispatchEvidence
		if json.Unmarshal(raw, &evidence) != nil || evidence.Invocation == nil {
			return nil, ErrConflict
		}
		if callRequestPurpose(evidence.Invocation.Request) == CallPurposeWorker {
			out = append(out, dispatch)
		}
	}
	return out, rows.Err()
}

func (s *Store) stoppedResponseCorrection(ctx context.Context, c LoopCommand, dispatch string, request InvocationRequest, inspection nativeTurnInspection) (bool, error) {
	if inspection.Binding != nil {
		code, found, err := s.responseProcessingRecorded(ctx, c.Run, dispatch)
		if err != nil || !found || code != string(ToolCodeMalformedBinding) {
			return false, errors.Join(ErrConflict, err)
		}
		return true, nil
	}
	if inspection.Submission != nil || inspection.Output != nil {
		_, found, err := s.checkpointSubmissionProcessing(ctx, c, dispatch, request)
		if err != nil || !found {
			return false, errors.Join(ErrConflict, err)
		}
		return true, nil
	}
	return false, nil
}
