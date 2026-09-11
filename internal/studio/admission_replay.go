package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func replayAdmission(ctx context.Context, tx *sql.Tx, input AdmissionSnapshot, out *RunManifest) (bool, error) {
	var id AgentRunID
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND node_run=?`, input.Lane.Room.Project, input.Origin.NodeRun.RunID).Scan(&id, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := decodeManifest(id, raw, out); err != nil {
		return true, err
	}
	canonical, err := json.Marshal(out.Admission)
	if err != nil {
		return true, err
	}
	if !bytes.Equal(canonical, raw) {
		return true, ErrConflict
	}
	old := out.Admission
	old.SelectionPolicy, old.Approval = RotationSnapshot{}, nil
	input.SelectionPolicy, input.Approval = RotationSnapshot{}, nil
	a, err := json.Marshal(old)
	if err != nil {
		return true, err
	}
	b, err := json.Marshal(input)
	if err != nil {
		return true, err
	}
	if !bytes.Equal(a, b) {
		return true, ErrConflict
	}
	return true, nil
}
