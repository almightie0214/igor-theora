package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const processDelegationSchema = `
CREATE TABLE IF NOT EXISTS studio_process_delegations(id TEXT PRIMARY KEY,project TEXT NOT NULL,command TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(project,command));
CREATE TABLE IF NOT EXISTS studio_process_delegation_heads(project TEXT NOT NULL,goal TEXT NOT NULL,task TEXT NOT NULL,delegation TEXT NOT NULL,PRIMARY KEY(project,goal,task));
CREATE TABLE IF NOT EXISTS studio_process_delegation_revocations(project TEXT NOT NULL,command TEXT NOT NULL,delegation TEXT NOT NULL,approver TEXT NOT NULL,PRIMARY KEY(project,command));
CREATE TRIGGER IF NOT EXISTS studio_process_delegations_no_update BEFORE UPDATE ON studio_process_delegations BEGIN SELECT RAISE(ABORT,'immutable process delegation'); END;
CREATE TRIGGER IF NOT EXISTS studio_process_delegations_no_delete BEFORE DELETE ON studio_process_delegations BEGIN SELECT RAISE(ABORT,'immutable process delegation'); END;
`

func delegationByCommand(ctx context.Context, tx *sql.Tx, project, command string) (out ProcessDelegation, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_delegations WHERE project=? AND command=?`, project, command).Scan(&out.ID, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &out.Payload)
		out.Digest = sha256.Sum256(raw)
	}
	return
}

func delegationHead(ctx context.Context, tx *sql.Tx, project, goal, task string) (out ProcessDelegation, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.payload FROM studio_process_delegation_heads h JOIN studio_process_delegations d ON d.id=h.delegation AND d.project=h.project WHERE h.project=? AND h.goal=? AND h.task=?`, project, goal, task).Scan(&out.ID, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &out.Payload)
		out.Digest = sha256.Sum256(raw)
	}
	return
}

func insertDelegation(ctx context.Context, tx *sql.Tx, out *ProcessDelegation, raw []byte) error {
	c := out.Payload
	head, err := delegationHead(ctx, tx, c.Project, c.Scope.Goal, c.Scope.Task)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if head.ID != c.Expected {
		return ErrConflict
	}
	out.ID, err = newID("delegation-")
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_process_delegations VALUES(?,?,?,?)`, out.ID, c.Project, c.Command, raw); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_process_delegation_heads VALUES(?,?,?,?) ON CONFLICT(project,goal,task) DO UPDATE SET delegation=excluded.delegation`, c.Project, c.Scope.Goal, c.Scope.Task, out.ID)
	return err
}

func activeDelegation(ctx context.Context, tx *sql.Tx, d ProcessDelegation, policy string) error {
	c := d.Payload
	if c.PolicyRevision != policy || c.ApprovedAt.After(time.Now()) || !c.ExpiresAt.After(time.Now()) {
		return ErrProcessAuthority
	}
	if err := validateApproval(c.ApprovalCommand); err != nil {
		return err
	}
	head, err := delegationHead(ctx, tx, c.Project, c.Scope.Goal, c.Scope.Task)
	if err != nil || head.ID != d.ID {
		return ErrProcessAuthority
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_process_delegation_revocations WHERE project=? AND delegation=?`, c.Project, d.ID).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrProcessAuthority
	}
	return nil
}
