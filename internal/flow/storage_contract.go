package flow

import (
	"context"
	"database/sql"
)

type StorageState uint8

const (
	StorageEmpty StorageState = iota
	StorageCurrent
	StorageInvalid
)

// InspectStorage is read-only; feature initialization is a separate owner call
// in Bridge's paired startup transaction.
func InspectStorage(ctx context.Context, tx *sql.Tx) (StorageState, error) {
	var tables, anchor int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND lower(name) GLOB 'flow_*'`).Scan(&tables); err != nil {
		return StorageInvalid, err
	}
	if tables == 0 {
		return StorageEmpty, nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND lower(name)='flow_goals'`).Scan(&anchor); err != nil {
		return StorageInvalid, err
	}
	if anchor != 1 {
		return StorageInvalid, nil
	}
	if currentSchema.Verify(ctx, tx) != nil && currentSchemaWithoutWorkAgents.Verify(ctx, tx) != nil {
		return StorageInvalid, nil
	}
	return StorageCurrent, nil
}

// InitializeFeatureStorage adds independent tables and refreshes current hold
// definitions before inspection. It never converts historical records.
func InitializeFeatureStorage(ctx context.Context, tx *sql.Tx) error {
	var anchor int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='flow_goals'`).Scan(&anchor); err != nil {
		return err
	}
	if anchor == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, executionResourceSchemaSQL+currentExecutionSchema+workflowSchema+preservedSourceSchema)
	return err
}

func InitializeStorage(ctx context.Context, tx *sql.Tx) error {
	state, err := InspectStorage(ctx, tx)
	if err != nil || state != StorageEmpty {
		if err != nil {
			return err
		}
		return errInvalidSchema
	}
	if _, err = tx.ExecContext(ctx, schemaSQL+executionResourceSchemaSQL+integrationSchemaSQL+executionScopeSchemaSQL+executionControlSchemaSQL+scopedExecutionControlSchemaSQL+tokenAllocationSchema+workAgentSchema+prerequisiteSchema+investigationSchema+knowledgeSchema+currentExecutionSchema+workflowSchema+preservedSourceSchema); err != nil {
		return err
	}
	return currentSchema.Verify(ctx, tx)
}
