package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type PreservedSourceConnectionCommand struct {
	Source, Command              string
	Project                      ProjectKey
	Workflow                     string
	SourceWorkflow               string
	AccountingIdentity           string
	WorkspaceExecution           string
	AccountingContext            string
	ActivationDigest             [32]byte
	Task                         TaskID
	SealDigest, AccountingDigest [32]byte
}

type PreservedSourceConnectionReceipt struct {
	PreservedSourceConnectionCommand
	Digest [32]byte
}

type PreservedSourceStatus struct {
	Protection    PreservedSourceProtectionReceipt
	Connection    *PreservedSourceConnectionReceipt
	Failure       string
	HeldResources []ExecutionResources
}

// ConnectPreservedSource binds a real current Workflow to owner-authenticated
// original workspace/accounting evidence. Guard authenticates Studio receipts
// and independently requires writer/descendant and workspace preservation proof.
func (r Root) ConnectPreservedSource(ctx context.Context, c PreservedSourceConnectionCommand, guard func(context.Context, PreservedSourceConnectionCommand) error) (out PreservedSourceConnectionReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if blank(c.Source) || blank(c.Command) || guard == nil || c.SealDigest == ([32]byte{}) || c.AccountingDigest == ([32]byte{}) {
		return out, ErrStaleRun
	}
	request, _ := json.Marshal(c)
	var replay bool
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_source_commands WHERE source=? AND command=?`, c.Source, c.Command).Scan(&prior, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if string(prior) != string(request) {
			return ErrStaleRun
		}
		replay = true
		return json.Unmarshal(raw, &out)
	})
	if err != nil || replay {
		return out, err
	}
	if err = guard(ctx, c); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, saved []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_source_commands WHERE source=? AND command=?`, c.Source, c.Command).Scan(&prior, &saved)
		if e == nil {
			if string(prior) != string(request) {
				return ErrStaleRun
			}
			return json.Unmarshal(saved, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = validatePreservedSourceTarget(ctx, tx, c.Project, c.Workflow, c.Task); e != nil {
			return e
		}
		accountingContext, e := preservedSourceAccountingContext(ctx, tx, c.Project, c.Workflow, c.AccountingContext)
		if e != nil {
			return e
		}
		var raw []byte
		if e = tx.QueryRowContext(ctx, `SELECT receipt FROM flow_preserved_sources WHERE source=?`, c.Source).Scan(&raw); e != nil {
			return e
		}
		var protection PreservedSourceProtectionReceipt
		if json.Unmarshal(raw, &protection) != nil || protection.Digest != c.SealDigest {
			return ErrStaleRun
		}
		if !preservedSourceWorkflowMatches(protection, c.Project, c.SourceWorkflow) {
			return ErrStaleRun
		}
		out.PreservedSourceConnectionCommand = c
		out.AccountingContext = accountingContext
		resolved, _ := json.Marshal(out.PreservedSourceConnectionCommand)
		out.Digest = sha256.Sum256(resolved)
		raw, _ = json.Marshal(out)
		if _, e = tx.ExecContext(ctx, `INSERT INTO flow_preserved_source_commands VALUES(?,?,?,?)`, c.Source, c.Command, request, raw); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_preserved_sources SET connection=?,failure='' WHERE source=?`, raw, c.Source); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_preserved_source_intents SET connected=1 WHERE source=? AND project=? AND workflow=? AND task=?`, c.Source, c.Project, c.Workflow, c.Task); e != nil {
			return e
		}
		// Operation holds survive connection. Only native confirmation reconciles
		// their original effect; Session replacement, lease and ack cannot do so.
		_, e = tx.ExecContext(ctx, `DELETE FROM flow_preserved_source_holds WHERE source=? AND kind='slot'`, c.Source)
		return e
	})
	return out, err
}

func preservedSourceWorkflowMatches(protection PreservedSourceProtectionReceipt, project ProjectKey, workflow string) bool {
	for _, source := range protection.Workflows {
		if source.Project == project && source.Workflow == workflow {
			return true
		}
	}
	return false
}

func validatePreservedSourceTarget(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string, task TaskID) error {
	var found TaskID
	err := tx.QueryRowContext(ctx, `SELECT w.task_id FROM flow_workflows w JOIN flow_current_workflows c ON c.project=w.project AND c.workflow_id=w.id AND c.task_id=w.task_id WHERE w.project=? AND w.id=?`, project, workflow).Scan(&found)
	if err != nil {
		return err
	}
	if found != task {
		return ErrStaleRun
	}
	return nil
}

// ValidatePreservedSourceTarget is the Flow owner port used by Studio's source
// accounting link. It authenticates identity, not Start/claim/effect authority.
func (r Root) ValidatePreservedSourceTarget(ctx context.Context, project ProjectKey, workflow string, task TaskID) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	return r.store.write(ctx, func(tx *sql.Tx) error { return validatePreservedSourceTarget(ctx, tx, project, workflow, task) })
}

func (r Root) PreservedSourceConnectionFailed(ctx context.Context, source, reason string) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if blank(source) || blank(reason) {
		return ErrStaleRun
	}
	return r.store.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE flow_preserved_sources SET failure=? WHERE source=?`, reason, source)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrStaleRun
		}
		return nil
	})
}

// QueryPreservedSource returns stored projections only, with no source reads,
// reconciliation, workspace restore, implicit Start or Session allocation.
func (r Root) QueryPreservedSource(ctx context.Context, source string) (out PreservedSourceStatus, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var protection, connection []byte
		if e := tx.QueryRowContext(ctx, `SELECT receipt,connection,failure FROM flow_preserved_sources WHERE source=?`, source).Scan(&protection, &connection, &out.Failure); e != nil {
			return e
		}
		if e := json.Unmarshal(protection, &out.Protection); e != nil {
			return e
		}
		if len(connection) != 0 {
			out.Connection = new(PreservedSourceConnectionReceipt)
			if e := json.Unmarshal(connection, out.Connection); e != nil {
				return e
			}
		}
		var e error
		out.HeldResources, e = loadPreservedSourceResourcesFor(ctx, tx, source)
		return e
	})
	return out, err
}

func loadPreservedSourceResources(ctx context.Context, tx *sql.Tx) ([]ExecutionResources, error) {
	return loadPreservedSourceResourcesFor(ctx, tx, "")
}

func loadPreservedSourceResourcesFor(ctx context.Context, tx *sql.Tx, source string) (out []ExecutionResources, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT resources FROM flow_preserved_source_holds WHERE (?='' OR source=?) ORDER BY source,identity`, source, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var scope ExecutionResources
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &scope); err != nil {
			return nil, err
		}
		out = append(out, scope)
	}
	return out, rows.Err()
}

func preservedSourceResourceBlocked(ctx context.Context, tx *sql.Tx, wanted ExecutionResources) (bool, error) {
	held, err := loadPreservedSourceResources(ctx, tx)
	if err != nil {
		return false, err
	}
	for _, scope := range held {
		if resourceScopesConflict(wanted, scope) {
			return true, nil
		}
	}
	return false, nil
}
