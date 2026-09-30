package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// This is fixed source provenance, not a claim or a source execution origin.
type PreservedSourceBinding struct {
	Source, SourceWorkflow, AccountingIdentity, WorkspaceExecution string
	AccountingContext                                              string
	SealDigest, AccountingDigest, ConnectionDigest                 [32]byte
}

func preservedSourceExecutionBinding(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string) (out *PreservedSourceBinding, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT connection FROM flow_preserved_sources WHERE json_extract(connection,'$.Project')=? AND json_extract(connection,'$.Workflow')=? ORDER BY source`, project, workflow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		if out != nil {
			return nil, ErrExecutionHeld
		}
		var raw []byte
		var receipt PreservedSourceConnectionReceipt
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		out = &PreservedSourceBinding{Source: receipt.Source, SourceWorkflow: receipt.SourceWorkflow, AccountingIdentity: receipt.AccountingIdentity, WorkspaceExecution: receipt.WorkspaceExecution, AccountingContext: receipt.AccountingContext, SealDigest: receipt.SealDigest, AccountingDigest: receipt.AccountingDigest, ConnectionDigest: receipt.Digest}
	}
	return out, rows.Err()
}

// ValidatePreservedSourceExecutionBinding checks only fixed provenance. Current
// execution scope/claim/resources remain authenticated by the ordinary owner.
func (r Root) ValidatePreservedSourceExecutionBinding(ctx context.Context, project ProjectKey, workflow string, task TaskID, wanted PreservedSourceBinding) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := validatePreservedSourceTarget(ctx, tx, project, workflow, task); err != nil {
			return err
		}
		binding, err := preservedSourceExecutionBinding(ctx, tx, project, workflow)
		if err != nil {
			return err
		}
		if binding == nil || !reflect.DeepEqual(*binding, wanted) {
			return ErrStaleRun
		}
		return nil
	})
}
