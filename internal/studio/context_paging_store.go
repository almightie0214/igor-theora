package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (s *Store) publishContextPaging(ctx context.Context, candidate contextPagingCandidate) (ContextView, error) {
	var published ContextView
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
		head, err := validateContextPagingCandidateTx(ctx, tx, candidate)
		if err != nil {
			return err
		}
		if head.PagingAttempt != nil && candidate.next.PagingAttempt != nil && head.PagingAttempt.Identity == candidate.next.PagingAttempt.Identity {
			published = head
			return nil
		}
		if err = commitContextPagingTx(ctx, tx, head, &candidate); err != nil {
			return err
		}
		published = candidate.next
		return nil
	})
	return published, err
}

func validateContextPagingCandidateTx(ctx context.Context, tx *sql.Tx, candidate contextPagingCandidate) (ContextView, error) {
	if err := checkRun(ctx, tx, candidate.lane, candidate.next.Run); err != nil {
		return ContextView{}, err
	}
	var headID string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, candidate.next.Run).Scan(&headID); err != nil || headID != candidate.head {
		return ContextView{}, ErrConflict
	}
	head, err := loadContextView(ctx, tx, candidate.next.Run, headID)
	if err != nil || head.Invocation == nil || activeWorkRevision(head.ActiveWork) != candidate.stateRevision {
		return ContextView{}, ErrConflict
	}
	_, history, err := canonicalContextContent(head.Invocation.Content)
	if err != nil || history != candidate.history || pagingActiveCutoffs(head, candidate) != nil {
		return ContextView{}, ErrConflict
	}
	effects, err := contextPagingEffectsTx(ctx, tx, head.Run)
	if err != nil || contextPagingCutoff(effects) != candidate.effects {
		return ContextView{}, ErrConflict
	}
	return head, nil
}

func commitContextPagingTx(ctx context.Context, tx *sql.Tx, head ContextView, candidate *contextPagingCandidate) error {
	if candidate.archive != nil {
		raw, err := json.Marshal(candidate.archive)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_context_archives(run_id,source,manifest) VALUES(?,?,?)`, head.Run, candidate.archive.Source, raw); err != nil {
			return err
		}
	}
	if err := saveContextView(ctx, tx, &candidate.next); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=? AND view_id=?`, candidate.next.ID, head.Run, head.ID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return ErrConflict
	}
	return nil
}

func pagingActiveCutoffs(head ContextView, candidate contextPagingCandidate) error {
	if head.ActiveWork == nil {
		if candidate.pending == ([32]byte{}) && candidate.pins == ([32]byte{}) {
			return nil
		}
		return ErrConflict
	}
	if contextPagingCutoff(head.ActiveWork.State.PendingInput) != candidate.pending || contextPagingCutoff(head.ActiveWork.State.Pins) != candidate.pins {
		return ErrConflict
	}
	return nil
}

func contextPagingEffectsTx(ctx context.Context, tx *sql.Tx, run AgentRunID) ([]ToolEffect, error) {
	rows, err := tx.QueryContext(ctx, `SELECT identity,kind,call_id,receipt,request_digest FROM (
 SELECT 'tool/' || call_id identity,'file' kind,call_id,receipt,request_digest FROM studio_tool_calls WHERE run_id=?
 UNION ALL SELECT 'process/' || call_id,'process',call_id,receipt,NULL FROM studio_process_calls WHERE run_id=?) ORDER BY identity`, run, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var effects []ToolEffect
	for rows.Next() {
		var effect ToolEffect
		var raw, digest []byte
		if err = rows.Scan(&effect.Dispatch, &effect.Kind, &effect.Call, &raw, &digest); err != nil {
			return nil, err
		}
		effect.Run = run
		if err = decodeToolEffect(&effect, raw, digest); err != nil {
			return nil, err
		}
		effects = append(effects, effect)
	}
	return effects, rows.Err()
}

func (s *Store) PageContext(ctx context.Context, lane LaneRef, run AgentRunID) (ContextView, error) {
	head, err := s.ContextHead(ctx, lane, run)
	if err != nil || head.Invocation == nil {
		return ContextView{}, err
	}
	request := cloneInvocationRequest(*head.Invocation)
	request.Private = nil
	head.Invocation = &request
	head.Mappings = retainedNativeMappings(request.Content, head.Mappings)
	wire, err := EncodeCodexInvocation(request, head.Mappings, nil)
	if err != nil {
		return ContextView{}, err
	}
	var model CatalogModel
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		o, err := loadCodexCatalog(ctx, tx, head.Invocation.RouteRevision)
		if err != nil || validateObservationBinding(ctx, tx, o.Binding) != nil {
			return ErrUnavailable
		}
		model, err = matchCodexCatalog(o, request)
		return err
	})
	if err != nil {
		return head, err
	}
	policy, err := contextPagingPolicy(request, wire, model)
	if err != nil {
		return head, err
	}
	effects, err := s.contextPagingEffects(ctx, lane, run)
	if err != nil {
		return ContextView{}, err
	}
	candidate, err := buildContextPagingCandidate(lane, head, policy, effects)
	if errors.Is(err, ErrContextUnchanged) {
		return head, nil
	}
	if err != nil {
		return ContextView{}, err
	}
	return s.publishContextPaging(ctx, candidate)
}

func (s *Store) contextPagingEffects(ctx context.Context, lane LaneRef, run AgentRunID) ([]ToolEffect, error) {
	var effects []ToolEffect
	for cursor := ""; ; {
		page, err := s.ToolEffects(ctx, lane, run, cursor, 100)
		if err != nil {
			return nil, err
		}
		effects = append(effects, page...)
		if len(page) < 100 {
			return effects, nil
		}
		cursor = page[len(page)-1].Dispatch
	}
}
