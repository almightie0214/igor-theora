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

// InspectStorage is read-only so Bridge can validate the paired Flow/Studio
// contract before either owner initializes or repairs anything.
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
	if anchor != 1 || currentSchema.Verify(ctx, tx) != nil && currentSchemaWithoutWorkAgents.Verify(ctx, tx) != nil {
		return StorageInvalid, nil
	}
	return StorageCurrent, nil
}

func InitializeStorage(ctx context.Context, tx *sql.Tx) error {
	state, err := InspectStorage(ctx, tx)
	if err != nil || state != StorageEmpty {
		if err != nil {
			return err
		}
		return errInvalidSchema
	}
	if _, err = tx.ExecContext(ctx, schemaSQL+executionResourceSchemaSQL+integrationSchemaSQL+executionScopeSchemaSQL+executionPolicySchemaSQL+executionControlSchemaSQL+scopedExecutionControlSchemaSQL+tokenAllocationSchema+workAgentSchema+prerequisiteSchema+investigationSchema+knowledgeSchema); err != nil {
		return err
	}
	return currentSchema.Verify(ctx, tx)
}
