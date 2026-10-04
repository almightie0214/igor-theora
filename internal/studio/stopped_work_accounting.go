package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Accounting handoff can retain local interruption only for the exact selected
// continuation Session and workspace. This exception never authorizes fresh work.
func stoppedAccountingContinuation(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, source RunManifest) ([]*RunManifest, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, source.ID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var result LoopResult
	if len(raw) == 0 {
		return nil, nil
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil, ErrConflict
	}
	if result.Stopped == nil {
		return nil, nil
	}
	q, p := a.Origin.WorkExecution, source.Admission.Origin.WorkExecution
	if q.FreshRecovery != nil || q.ContextSourceRun != p.RunID || q.WorkspaceSourceRun != p.RunID || q.AccountingSourceRun != p.RunID || q.SelectedSession != source.Admission.Session {
		return nil, ErrConflict
	}
	if err := validateAdmissionSessionPreparation(ctx, tx, &a); err != nil {
		return nil, err
	}
	if a.SessionPreparation.Fresh {
		return nil, ErrConflict
	}
	if err := validateStoppedWorkResult(ctx, tx, source, result); err != nil {
		return nil, err
	}
	return []*RunManifest{&source}, nil
}
