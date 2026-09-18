package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// GateRecoverySource is trusted composition material, never a public API payload
// or renewed execution claim. It binds confirmation to the immutable failed Run.
type GateRecoverySource struct {
	Request      ExecutionRequest
	Material     ClaimMaterial
	ResultDigest [32]byte
}

func (r Root) ReadGateRecoverySource(ctx context.Context, project ProjectKey, run string) (out GateRecoverySource, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readGateRecoverySource(ctx, tx, project, run)
		return e
	})
	return out, err
}

func readGateRecoverySource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out GateRecoverySource, err error) {
	out, err = readStoppedGateClaim(ctx, tx, project, run)
	if err != nil {
		return out, err
	}
	_, g, s, err := loadDevelopmentSnapshot(ctx, tx, out.Request, 1)
	if err != nil {
		return out, err
	}
	b, ok := developmentBinding(g, out.Request.Node)
	if !ok || b.Stage != DevelopmentGate || b.Retired {
		return out, ErrResumeDenied
	}
	latest := false
	for _, n := range s.Nodes {
		if n.ID == b.ID && n.RunID == run && n.State == NodeParked {
			latest = true
		}
	}
	if !latest {
		return out, ErrResumeDenied
	}
	out.Material, err = readClaimDefinition(ctx, tx, out.Request)
	if err != nil {
		return out, err
	}
	out.Material, err = readClaimInputs(ctx, tx, out.Request, out.Material)
	return out, err
}

// Recover the original durable claim; this is evidence, not a new claim token.
func readStoppedGateClaim(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out GateRecoverySource, err error) {
	var digest []byte
	var epoch int64
	var token string
	err = tx.QueryRowContext(ctx, "SELECT result_digest,epoch,claim_token FROM flow_runs WHERE project=? AND id=? AND state='suspended'", project, run).Scan(&digest, &epoch, &token)
	if err != nil {
		return out, err
	}
	copy(out.ResultDigest[:], digest)
	rows, err := tx.QueryContext(ctx, "SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND command_id IS NOT NULL ORDER BY sequence DESC", project, run)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			break
		}
		var c ClaimReceipt
		if json.Unmarshal(raw, &c) == nil && c.Request != nil && c.Request.Epoch == epoch && c.Request.ClaimToken == token {
			out.Request = *c.Request
			break
		}
	}
	rowErr := rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if rowErr != nil {
		return out, rowErr
	}
	if out.Request.RunID != run || out.Request.Project != project || len(digest) != 32 {
		return out, ErrResumeDenied
	}
	return out, err
}

func validateGateStoppedResources(ctx context.Context, tx *sql.Tx, q ExecutionRequest, scope ExecutionResources) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&raw); err != nil {
		return err
	}
	var retained ExecutionResources
	if err := json.Unmarshal(raw, &retained); err != nil {
		return err
	}
	if !reflect.DeepEqual(retained, scope) || !reflect.DeepEqual(q.Resources, scope) {
		return ErrIntegrationReconciliationRequired
	}
	return nil
}
