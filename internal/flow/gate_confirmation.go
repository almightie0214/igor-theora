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

type ConfirmGateStoppedCommand struct {
	Project        ProjectKey
	CommandID, Run string
	ResultDigest   [32]byte
	Gate           ReviewGateReference
	Candidate      ReviewCandidateReference
	Resources      ExecutionResources
}

// ConfirmGateStopped accepts only the trusted Studio gate owner's sealed process
// evidence. The host must verify it; no public route accepts caller safety flags.
// It does not change the original result, issue a gate pass or re-execute anything.
func (r Root) ConfirmGateStopped(ctx context.Context, c ConfirmGateStoppedCommand) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return err
	}
	if c.Gate.Path == "" || c.Gate.Digest == ([32]byte{}) {
		return ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("gate_stopped", c)
	scope, err := normalizeResourceScope(c.Resources)
	if err != nil {
		return err
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var prior ConfirmGateStoppedCommand
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &prior)
		if err != nil || found {
			return err
		}
		src, err := readGateRecoverySource(ctx, tx, c.Project, c.Run)
		if err != nil {
			return err
		}
		if src.ResultDigest != c.ResultDigest {
			return ErrStaleRun
		}
		var prep struct{ Candidate *ReviewCandidateReference }
		if json.Unmarshal(src.Material.Inputs["preparation"].Payload, &prep) != nil || prep.Candidate == nil || *prep.Candidate != c.Candidate {
			return ErrInvalidResult
		}
		unknown, err := unresolvedCalls(ctx, tx, c.Project, c.Run)
		if err != nil {
			return err
		}
		if unknown {
			return ErrIntegrationReconciliationRequired
		}
		if err = validateGateStoppedResources(ctx, tx, src.Request, scope); err != nil {
			return err
		}
		if err = confirmGateExecutionOperation(ctx, tx, src.Request); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO flow_gate_confirmations(project,run_id,result_digest,evidence) VALUES(?,?,?,?)", c.Project, c.Run, c.ResultDigest[:], canonicalJSON(c)); err != nil {
			return err
		}
		q := src.Request
		if _, err = tx.ExecContext(ctx, "DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='quarantined'", c.Project, c.Run, q.Epoch, q.ClaimToken); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(q.Node), c.Run, digest, c)
	})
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

func gateStopConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (bool, error) {
	var confirmed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_gate_confirmations c JOIN flow_runs r ON r.project=c.project AND r.id=c.run_id AND r.result_digest=c.result_digest WHERE c.project=? AND c.run_id=?)`, project, run).Scan(&confirmed)
	return confirmed, err
}
