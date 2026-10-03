package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// HTTP diagnostics describe the response, never replay permission or effect
// settlement. Only the already sanitized provider error classification is public.
type RunDispatchObservation struct {
	Dispatch             string
	Status               int
	ErrorType, ErrorCode string
}

type RunSelectionObservation struct{ Invocation, AccountName, AccountRef, Reason string }

func executionSelectionObservations(ctx context.Context, tx *sql.Tx, run AgentRunID) ([]RunSelectionObservation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT reference FROM studio_run_evidence WHERE run_id=? AND kind=? ORDER BY sequence`, run, EvidenceSelectionFailure)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunSelectionObservation{}
	for rows.Next() {
		var item RunSelectionObservation
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func executionDispatchObservations(ctx context.Context, tx *sql.Tx, run AgentRunID) ([]RunDispatchObservation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT i.dispatch,r.evidence FROM studio_http_intents i JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? ORDER BY i.rowid`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunDispatchObservation{}
	for rows.Next() {
		var dispatch string
		var raw []byte
		if err := rows.Scan(&dispatch, &raw); err != nil {
			return nil, err
		}
		var evidence DispatchEvidence
		if err := json.Unmarshal(raw, &evidence); err != nil {
			return nil, err
		}
		if evidence.Status < 400 {
			continue
		}
		item := RunDispatchObservation{Dispatch: dispatch, Status: evidence.Status}
		if evidence.OAuth != nil && evidence.OAuth.HTTPError != nil {
			item.ErrorType, item.ErrorCode = evidence.OAuth.HTTPError.Type, evidence.OAuth.HTTPError.Code
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
