package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"time"
)

// ProcessApprovalStatus separates immutable approval evidence from current
// usability. Querying a revoked/expired receipt never renews it or rewrites Runs.
type ProcessApprovalStatus struct {
	Approval     ProcessApproval
	Revocations  []ProcessRevocation
	Expired      bool
	PolicyStale  bool
	ProfileStale bool
}

type ProcessRevocation struct {
	Project, Command, ApprovalID, Approver string
}

// ProcessApprovalByCommand is the reconnect boundary for an approval submission.
// It returns the original risk digest even when the supported notice has changed.
func (s *Store) ProcessApprovalByCommand(ctx context.Context, caller ProcessCaller, project, command string) (out ProcessApprovalStatus, err error) {
	if err = caller.validate(project); err != nil {
		return out, err
	}
	if !validKey(command) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if e := tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_approvals WHERE project=? AND command=?`, project, command).Scan(&out.Approval.ID, &raw); e != nil {
			return e
		}
		if e := json.Unmarshal(raw, &out.Approval.Payload); e != nil {
			return e
		}
		out.Approval.Digest = sha256.Sum256(raw)
		out.Expired = !out.Approval.Payload.ExpiresAt.After(time.Now())
		out.PolicyStale = out.Approval.Payload.PolicyRevision != caller.PolicyRevision
		out.ProfileStale = validateApproval(out.Approval.Payload) != nil
		rows, e := tx.QueryContext(ctx, `SELECT project,command,approval,approver FROM studio_process_revocations WHERE project=? AND approval=? ORDER BY command`, project, out.Approval.ID)
		if e != nil {
			return e
		}
		defer rows.Close()
		out.Revocations = []ProcessRevocation{}
		for rows.Next() {
			var r ProcessRevocation
			if e = rows.Scan(&r.Project, &r.Command, &r.ApprovalID, &r.Approver); e != nil {
				return e
			}
			out.Revocations = append(out.Revocations, r)
		}
		return rows.Err()
	})
	if err != nil {
		return ProcessApprovalStatus{}, err
	}
	return out, nil
}
