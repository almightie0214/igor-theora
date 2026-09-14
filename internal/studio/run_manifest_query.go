package studio

import (
	"context"
	"database/sql"
	"fmt"
)

// NodeRunManifest resolves the unique existing admission before attempting any
// new admission. No rows means that the first admission never committed.
func (s *Store) NodeRunManifest(ctx context.Context, project, nodeRun string) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		var id AgentRunID
		if err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND node_run=?`, project, nodeRun).Scan(&id, &raw); err != nil {
			return err
		}
		if err := decodeManifest(id, raw, &out); err != nil {
			return fmt.Errorf("%w: retained manifest: %v", ErrConflict, err)
		}
		if err := validateRetainedNodeRun(ctx, tx, out, project, nodeRun); err != nil {
			return fmt.Errorf("%w: retained manifest: %v", ErrConflict, err)
		}
		return nil
	})
	return
}

func validateRetainedNodeRun(ctx context.Context, tx *sql.Tx, m RunManifest, project, nodeRun string) error {
	a := m.Admission
	if a.Origin.Kind != OriginNodeRun || a.Origin.NodeRun == nil || a.Origin.Room != nil {
		return ErrConflict
	}
	if a.Origin.NodeRun.Project != project || a.Origin.NodeRun.RunID != nodeRun || a.Lane.Room.Project != project {
		return ErrConflict
	}
	crew, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		return err
	}
	if _, err = admissionSnapshot(AdmissionCommand{Lane: a.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget, fix: a.Fix, review: a.Review}); err != nil {
		return err
	}
	return checkLane(ctx, tx, a.Lane)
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
