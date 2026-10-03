package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// The phase fence and immutable selection prove absence of transport, even when
// encoding or a changed grant prevents intent admission. Unknown intents never
// take this path. Unsupported continuation stays in the rejected common request.
func (e *CodexExecutor) refuseUnsentCodex(ctx context.Context, c CodexDispatchCommand, cause error) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	reason, accountUnavailable := codexRefusalClassification(cause)
	view, err := e.store.recordCodexRefusal(persist, c, reason, accountUnavailable)
	if err != nil {
		return cause // no Store proof: preserve the original unresolved boundary
	}
	if !accountUnavailable {
		return &codexContextPark{view: view, reason: reason}
	}
	failure := accountSelectionError(c.Prepared, selectionFailure(ErrAccountUnavailable, reason))
	selection := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: c.Request.ID, Dispatch: c.Request.ID + "-http", Claim: c.Claim}
	if err := e.store.persistSelectionFailure(persist, selection, failure); err != nil {
		return errors.Join(cause, err)
	}
	return &codexContextPark{view: view, reason: "account_unavailable"}
}

func codexRefusalClassification(cause error) (string, bool) {
	reason := "invocation_unavailable"
	if reasons := selectionFailureReasons(cause); len(reasons) != 0 {
		reason = reasons[0]
	}
	return reason, errors.Is(cause, ErrAccountUnavailable)
}

func (s *Store) recordCodexRefusal(ctx context.Context, c CodexDispatchCommand, reason string, accountUnavailable bool) (view string, err error) {
	_, digest, err := CanonicalInvocationRequest(c.Request)
	if err != nil {
		return "", err
	}
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		reservation, err := codexRefusalAuthority(ctx, tx, c)
		if err != nil {
			return err
		}
		if err = validateCodexContextRequest(ctx, tx, c); err != nil {
			return err
		}
		if err = saveCallNoSendTx(ctx, tx, reservation); err != nil {
			return err
		}
		v, err := loadContextView(ctx, tx, c.Run, c.ContextView)
		if err != nil {
			return err
		}
		v.Previous, v.ID = v.ID, ""
		v.Mappings = slices.Clone(c.Mappings)
		v.Invocation, v.CommonDigest, v.EnvelopeDigest = &c.Request, &digest, [32]byte{}
		v.Observation = ContextObservation{} // no validated wire measurement
		v.Rejected = &ContextRejection{Dispatch: reservation.Binding.Dispatch, Operation: reservation}
		if accountUnavailable {
			v.PreparationReasons = []string{reason}
			parkContext(&v, "account_unavailable", "repair account state, then explicitly request Task execution")
		} else {
			parkContext(&v, reason, "repair unsupported request or account binding; preserve all private material and effects")
		}
		if err = saveContextView(ctx, tx, &v); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, v.ID, c.Run); err != nil {
			return err
		}
		view = v.ID
		return saveInvocationMeter(ctx, tx, contextRejectionEvidence(v), "context/"+v.ID, "studio-context:"+v.ID)
	})
	return
}

func codexRefusalAuthority(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand) (r CallOperation, err error) {
	var raw []byte
	if err = checkRun(ctx, tx, c.Lane, c.Run); err != nil {
		return
	}
	if err = tx.QueryRowContext(ctx, `SELECT request FROM studio_loops WHERE run_id=? AND result IS NULL`, c.Run).Scan(&raw); err != nil {
		return
	}
	var loop LoopCommand
	if json.Unmarshal(raw, &loop) != nil || !loop.CodexComposition || loop.NativeRequestDigest == "" {
		return r, ErrConflict
	}
	var selected SelectionReceipt
	var reserved []byte
	if err = tx.QueryRowContext(ctx, `SELECT s.receipt,r.receipt FROM studio_selections s JOIN studio_call_operations r ON r.selection=s.id WHERE s.id=? AND json_extract(s.owner,'$.Studio.AgentRun')=?`, c.Selection, c.Run).Scan(&raw, &reserved); err != nil {
		return
	}
	if json.Unmarshal(raw, &selected) != nil || json.Unmarshal(reserved, &r) != nil || r.OperationID == "" || r.Binding != selected.Binding || selected.Binding.Invocation != c.Request.ID {
		return r, ErrConflict
	}
	if err = validateSelectedCodexRequest(selected, c.Request); err != nil {
		return
	}
	var intents int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_intents WHERE dispatch=?`, r.Binding.Dispatch).Scan(&intents); err == nil && intents != 0 {
		err = ErrConflict
	}
	return
}
