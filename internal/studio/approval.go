package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const ProcessRiskRevision = "studio-process-profiles/v1"

// ApprovalCommand is supplied only by an authenticated Project operator, never
// by the Agent or model. No public HTTP approval endpoint is exposed here.
type ApprovalCommand struct {
	DelegationID    string                  `json:",omitempty"`
	Binding         DelegatedProcessBinding `json:",omitzero"`
	Project         string
	Command         string
	Approver        string
	PolicyRevision  string
	Profile         string
	ProfileRevision uint64
	Platform        string
	ScopeDigest     [32]byte
	RiskRevision    string
	RiskDigest      [32]byte
	ApprovedAt      time.Time
	ExpiresAt       time.Time
}
type ProcessApproval struct {
	ID      string
	Digest  [32]byte
	Payload ApprovalCommand
}

func validateApproval(c ApprovalCommand) error {
	if (c.DelegationID == "") != (c.Binding == (DelegatedProcessBinding{})) {
		return ErrProcessAuthority
	}
	for _, key := range []string{c.Project, c.Command, c.Approver, c.PolicyRevision} {
		if !validKey(key) {
			return errors.New("invalid approval identity")
		}
	}
	p, err := processProfile(c.Profile, c.Platform, c.ProfileRevision)
	if err != nil || c.RiskRevision != p.RiskRevision || c.RiskDigest != p.RiskDigest {
		return ErrProcessProfileStale
	}
	if c.ScopeDigest == ([32]byte{}) || c.ApprovedAt.IsZero() || !c.ExpiresAt.After(c.ApprovedAt) {
		return errors.New("invalid approval scope or lifetime")
	}
	return nil
}

// ApproveProcess atomically selects the exact profile and explicitly approves its
// notice/scope. No separate mutable default can silently broaden this approval.
func (s *Store) ApproveProcess(ctx context.Context, caller ProcessCaller, c ApprovalCommand) (out ProcessApproval, err error) {
	if c.DelegationID != "" || c.Binding != (DelegatedProcessBinding{}) {
		return out, ErrProcessAuthority
	}
	if err = caller.validate(c.Project); err != nil {
		return out, err
	}
	if c.Approver != caller.Principal || c.PolicyRevision != caller.PolicyRevision {
		return out, ErrProcessAuthority
	}
	if err = validateApproval(c); err != nil {
		return out, err
	}
	c.ApprovedAt = c.ApprovedAt.UTC()
	c.ExpiresAt = c.ExpiresAt.UTC()
	data, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	out.Payload = c
	out.Digest = sha256.Sum256(data)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var old []byte
		e := tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_approvals WHERE project=? AND command=?`, c.Project, c.Command).Scan(&out.ID, &old)
		if e == nil {
			if string(old) != string(data) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		now := time.Now()
		if c.ApprovedAt.After(now) || !c.ExpiresAt.After(now) {
			return errors.New("approval not currently valid")
		}
		out.ID, e = newID("approval-")
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_process_approvals VALUES(?,?,?,?)`, out.ID, c.Project, c.Command, data)
		return e
	})
	if err != nil {
		return ProcessApproval{}, err
	}
	return out, nil
}

// RevokeProcess adds permanent evidence without rewriting the original receipt.
func (s *Store) RevokeProcess(ctx context.Context, caller ProcessCaller, project, id, command string) error {
	if err := caller.validate(project); err != nil {
		return err
	}
	approver := caller.Principal
	for _, key := range []string{project, id, command, approver} {
		if !validKey(key) {
			return errors.New("invalid revocation")
		}
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var found string
		if e := tx.QueryRowContext(ctx, `SELECT id FROM studio_process_approvals WHERE id=? AND project=?`, id, project).Scan(&found); e != nil {
			return e
		}
		var oldID, oldApprover string
		e := tx.QueryRowContext(ctx, `SELECT approval,approver FROM studio_process_revocations WHERE project=? AND command=?`, project, command).Scan(&oldID, &oldApprover)
		if e == nil {
			if oldID != id || oldApprover != approver {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_process_revocations VALUES(?,?,?,?)`, project, command, id, approver)
		return e
	})
}
func loadAdmissionApproval(ctx context.Context, tx *sql.Tx, project string, scope ExecutionScope) (*ProcessApproval, error) {
	if scope.Profile == "" {
		if scope.Revision != 0 || scope.Platform != "" || scope.ApprovalID != "" {
			return nil, errors.New("incomplete process selection")
		}
		return nil, nil
	}
	var a ProcessApproval
	var data []byte
	e := tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_approvals WHERE id=? AND project=? AND NOT EXISTS(SELECT 1 FROM studio_process_revocations WHERE approval=studio_process_approvals.id)`, scope.ApprovalID, project).Scan(&a.ID, &data)
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(data, &a.Payload); e != nil {
		return nil, e
	}
	a.Digest = sha256.Sum256(data)
	if e = validateExecutionApproval(ctx, tx, a.Payload, project, scope); e != nil {
		return nil, e
	}
	return &a, nil
}

func validateExecutionApproval(ctx context.Context, tx *sql.Tx, c ApprovalCommand, project string, scope ExecutionScope) error {
	if c.DelegationID != "" {
		if err := validateApprovalDelegation(ctx, tx, c); err != nil {
			return err
		}
	}
	if c.DelegationID != "" && (c.Binding.Workspace != scope.Workspace || c.Binding.Scratch != scope.Scratch) {
		return ErrProcessAuthority
	}
	if err := validateApproval(c); err != nil {
		return err
	}
	if c.Project != project || c.ApprovedAt.After(time.Now()) || c.Profile != scope.Profile || c.ProfileRevision != scope.Revision || c.Platform != scope.Platform || c.ScopeDigest != scope.ScopeDigest || !c.ExpiresAt.After(time.Now()) {
		return errors.New("approval binding or lifetime mismatch")
	}
	return nil
}
