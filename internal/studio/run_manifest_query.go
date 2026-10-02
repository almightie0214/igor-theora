package studio

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// WorkExecutionManifest resolves the unique existing admission before attempting any
// new admission. No rows means that the first admission never committed.
func (s *Store) WorkExecutionManifest(ctx context.Context, project, execution string) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var id AgentRunID
		if err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND work_execution=?`, project, execution).Scan(&id, &raw); err != nil {
			return err
		}
		if err := decodeManifest(id, raw, &out); err != nil {
			return fmt.Errorf("%w: retained manifest: %v", ErrConflict, err)
		}
		return validateRetainedWorkExecution(ctx, tx, out, project, execution)
	})
	return
}

func validateRetainedWorkExecution(ctx context.Context, tx *sql.Tx, m RunManifest, project, execution string) error {
	a := m.Admission
	if a.Origin.Kind != OriginWorkExecution || a.Origin.WorkExecution == nil || a.Origin.Room != nil {
		return ErrConflict
	}
	if a.Origin.WorkExecution.Project != project || a.Origin.WorkExecution.RunID != execution || a.Lane.Room.Project != project {
		return ErrConflict
	}
	crew, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		return fmt.Errorf("%w: retained Crew: %v", ErrConflict, err)
	}
	if _, err = admissionSnapshot(AdmissionCommand{Lane: a.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget, fix: a.Fix, review: a.Review}); err != nil {
		return fmt.Errorf("%w: retained admission: %v", ErrConflict, err)
	}
	// An absent exact Lane makes this packet non-executable. Operational SQL
	// errors remain distinct: they cannot establish that fresh recovery is safe.
	err = checkLane(ctx, tx, a.Lane)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: retained Lane missing", ErrConflict)
	}
	return err
}

// Run admission remains immutable when Flow transfers an expired call-wait claim.
func (s *Store) RunManifest(ctx context.Context, project string, id AgentRunID) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE project=? AND run_id=?`, project, id).Scan(&raw); err != nil {
			return err
		}
		return decodeManifest(id, raw, &out)
	})
	return
}
