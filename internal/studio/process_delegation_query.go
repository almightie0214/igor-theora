package studio

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type ProcessDelegationStatus struct {
	Delegation                                     ProcessDelegation
	Revocations                                    []ProcessDelegationRevocation
	Expired, PolicyStale, ProfileStale, Superseded bool
}

type ProcessDelegationRevocation struct{ Project, Command, DelegationID, Approver string }

func (s *Store) ProcessDelegationByID(ctx context.Context, project, id string) (out ProcessDelegation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var command string
		if e := tx.QueryRowContext(ctx, `SELECT command FROM studio_process_delegations WHERE project=? AND id=?`, project, id).Scan(&command); e != nil {
			return e
		}
		var e error
		out, e = delegationByCommand(ctx, tx, project, command)
		return e
	})
	return
}

func (s *Store) ProcessDelegationByCommand(ctx context.Context, caller ProcessCaller, project, command string) (out ProcessDelegationStatus, err error) {
	if err = caller.validate(project); err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		d, e := delegationByCommand(ctx, tx, project, command)
		if e != nil {
			return e
		}
		out.Delegation = d
		out.Expired = !d.Payload.ExpiresAt.After(time.Now())
		out.PolicyStale = d.Payload.PolicyRevision != caller.PolicyRevision
		out.ProfileStale = validateApproval(d.Payload.ApprovalCommand) != nil
		head, e := delegationHead(ctx, tx, project, d.Payload.Scope.Goal, d.Payload.Scope.Task)
		if e != nil {
			return e
		}
		out.Superseded = head.ID != d.ID
		rows, e := tx.QueryContext(ctx, `SELECT project,command,delegation,approver FROM studio_process_delegation_revocations WHERE project=? AND delegation=? ORDER BY command`, project, d.ID)
		if e != nil {
			return e
		}
		defer rows.Close()
		out.Revocations = []ProcessDelegationRevocation{}
		for rows.Next() {
			var r ProcessDelegationRevocation
			if e = rows.Scan(&r.Project, &r.Command, &r.DelegationID, &r.Approver); e != nil {
				return e
			}
			out.Revocations = append(out.Revocations, r)
		}
		return rows.Err()
	})
	return
}

// CurrentProcessDelegation is a trusted composition query for a task ceiling.
// It returns history even when unusable; AuthorizeDelegatedProcess checks use.
func (s *Store) CurrentProcessDelegation(ctx context.Context, project, goal, task string) (out ProcessDelegation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error { var e error; out, e = delegationHead(ctx, tx, project, goal, task); return e })
	return
}

func (s *Store) RevokeProcessDelegation(ctx context.Context, caller ProcessCaller, project, id, command string) error {
	if err := caller.validate(project); err != nil {
		return err
	}
	if !validKey(command) || !validKey(id) {
		return ErrConflict
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var found string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM studio_process_delegations WHERE project=? AND id=?`, project, id).Scan(&found); err != nil {
			return err
		}
		var old, approver string
		err := tx.QueryRowContext(ctx, `SELECT delegation,approver FROM studio_process_delegation_revocations WHERE project=? AND command=?`, project, command).Scan(&old, &approver)
		if err == nil {
			if old != id || approver != caller.Principal {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_process_delegation_revocations VALUES(?,?,?,?)`, project, command, id, caller.Principal)
		return err
	})
}
