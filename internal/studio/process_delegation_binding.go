package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

func delegatedGateScope(scope ProcessDelegationScope, c StructuralGateCommand) error {
	o := c.Workspace.Origin
	if scope.GitRepository != c.Workspace.GitRepository || scope.GoExecutable != c.GoExecutable || scope.Goal != o.Goal || scope.Task != o.Task {
		return ErrProcessAuthority
	}
	return nil
}

func validateGateDelegatedApproval(ctx context.Context, tx *sql.Tx, p ProcessApproval, c StructuralGateCommand) error {
	if p.Payload.DelegationID == "" {
		return nil
	}
	if p.Payload.Binding.Kind != "gate" {
		return ErrProcessAuthority
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM studio_process_delegations WHERE project=? AND id=?`, p.Payload.Project, p.Payload.DelegationID).Scan(&raw); err != nil {
		return err
	}
	var grant ProcessDelegationCommand
	if err := json.Unmarshal(raw, &grant); err != nil {
		return err
	}
	return delegatedGateScope(grant.Scope, c)
}

func validateAgentDelegatedApproval(p *ProcessApproval, a AdmissionSnapshot) error {
	if p == nil || p.Payload.DelegationID == "" {
		return nil
	}
	b := p.Payload.Binding
	q := a.Origin.WorkExecution
	if q == nil || b.Kind != "process" || b.Goal != q.Goal || b.Task != q.Task || b.Run != q.RunID || b.CrewDigest != a.CrewDigest {
		return ErrProcessAuthority
	}
	return nil
}
