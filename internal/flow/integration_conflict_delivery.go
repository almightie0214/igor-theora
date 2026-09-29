package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Receipt confirms durable consumer acceptance only. The incident is an opaque
// Maestro-owned identity; it grants no execution, effect, or repair authority.
type IntegrationConflictReceipt struct {
	Identity    string
	WorkflowRun string
	Incident    string
}

// QueryIntegrationConflicts is a durable, project-scoped outbox query ordered by
// source event sequence. Repeated delivery returns the same immutable identity.
// It works before runtime initialization after reopening Flow. Consumers should
// also QueryBundle for the current revision; source revisions never move on ack.
func (r Root) QueryIntegrationConflicts(ctx context.Context, project ProjectKey, pendingOnly bool) ([]IntegrationConflictNotification, error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(project, "conflict_query"); err != nil {
		return nil, err
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, `SELECT n.evidence,a.evidence FROM flow_integration_conflicts n LEFT JOIN flow_integration_conflict_receipts a ON a.identity=n.identity WHERE n.project=? AND (?=0 OR a.identity IS NULL) ORDER BY n.sequence,n.identity`, project, pendingOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IntegrationConflictNotification
	for rows.Next() {
		var n IntegrationConflictNotification
		var raw, ack []byte
		if err := rows.Scan(&raw, &ack); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &n); err != nil {
			return nil, err
		}
		if len(ack) > 0 {
			if err := json.Unmarshal(ack, &n.Receipt); err != nil {
				return nil, err
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func persistConflictReceipt(ctx context.Context, tx *sql.Tx, want IntegrationConflictReceipt) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_conflict_receipts WHERE identity=?", want.Identity).Scan(&raw)
	if err == nil {
		var stored IntegrationConflictReceipt
		if err := json.Unmarshal(raw, &stored); err != nil {
			return err
		}
		if stored != want {
			return ErrIdempotencyConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_integration_conflict_receipts(identity,evidence) VALUES(?,?)", want.Identity, canonicalJSON(want))
	return err
}
