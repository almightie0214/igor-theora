package studio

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

func InspectStorage(ctx context.Context, tx *sql.Tx) (StorageState, error) {
	var tables, anchor int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND lower(name) GLOB 'studio_*'`).Scan(&tables); err != nil {
		return StorageInvalid, err
	}
	if tables == 0 {
		return StorageEmpty, nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND lower(name)='studio_rooms'`).Scan(&anchor); err != nil {
		return StorageInvalid, err
	}
	if anchor != 1 {
		return StorageInvalid, nil
	}
	if currentSchema.Verify(ctx, tx) != nil || validateCredentialStorage(ctx, tx) != nil || validateRuntimeStorage(ctx, tx) != nil {
		return StorageInvalid, nil
	}
	return StorageCurrent, nil
}

// InitializeFeatureStorage initializes independent current tables without
// deriving Session state or compact summaries from historical owner records.
func InitializeFeatureStorage(ctx context.Context, tx *sql.Tx) error {
	var anchor int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='studio_rooms'`).Scan(&anchor); err != nil {
		return err
	}
	if anchor == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, currentExecutionSchema+sessionSchema+preservedSourceSchema+authoringSchema)
	return err
}

func InitializeStorage(ctx context.Context, tx *sql.Tx) error {
	state, err := InspectStorage(ctx, tx)
	if err != nil || state != StorageEmpty {
		if err != nil {
			return err
		}
		return ErrConflict
	}
	_, err = tx.ExecContext(ctx, schemaSQL+manifestSchemaSQL+accountsSchemaSQL+rotationSchemaSQL+dispatchSchemaSQL+toolsSchemaSQL+processSchemaSQL+continuationSchemaSQL+loopSchemaSQL+progressSchemaSQL+budgetSchemaSQL+observationSchemaSQL+laneMessagesSchemaSQL+tokenSupervisionSchema+processDelegationSchema+temporaryToolSchema+logTimeSchema+runLogObservationSchema+implementationFinalizationSchema+learningCandidateSchemaSQL+toolConsumptionSchema+activeWorkSchema+projectSourceSchemaSQL+retrievalObservationSchemaSQL+contextPagingSchemaSQL+currentExecutionSchema+sessionSchema+preservedSourceSchema+authoringSchema)
	if err != nil {
		return err
	}
	return currentSchema.Verify(ctx, tx)
}
