package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

func classifyChatError(status int, body []byte) ChatOutcome {
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if status == 400 && json.Unmarshal(body, &failure) == nil && failure.Error.Code == "context_length_exceeded" {
		return ContextCapacityExceeded
	}
	return classifyChatStatus(status)
}

// Use durable response evidence within the same Run, independent of dispatch,
// selection or account identity. Rotation cannot make an unchanged view fit.
func rejectRepeatedContext(ctx context.Context, tx *sql.Tx, run AgentRunID, digest [32]byte) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch WHERE i.run_id=?`, run)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var evidence DispatchEvidence
		if err := json.Unmarshal(raw, &evidence); err != nil {
			return err
		}
		if evidence.RequestDigest == digest && evidence.Output.Outcome == ContextCapacityExceeded {
			return ErrContextCapacity
		}
	}
	return rows.Err()
}
