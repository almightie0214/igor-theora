package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type PreservedSourceIntentCommand struct {
	Source, Command   string
	Project           ProjectKey
	Workflow          string
	Task              TaskID
	AccountingContext string
	ActivationDigest  [32]byte
}

// BeginPreservedSourceConnection records the requested target before native
// source IO. Failure cannot admit that family with empty code/new accounting.
func (r Root) BeginPreservedSourceConnection(ctx context.Context, c PreservedSourceIntentCommand) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	raw, _ := json.Marshal(c)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		var prior []byte
		err := tx.QueryRowContext(ctx, `SELECT request FROM flow_preserved_source_intents WHERE source=?`, c.Source).Scan(&prior)
		if err == nil {
			if string(prior) != string(raw) {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err = validatePreservedSourceTarget(ctx, tx, c.Project, c.Workflow, c.Task); err != nil {
			return err
		}
		key, err := preservedSourceAccountingContext(ctx, tx, c.Project, c.Workflow, c.AccountingContext)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_preserved_source_intents(source,project,workflow,task,context_key,command,request) VALUES(?,?,?,?,?,?,?)`, c.Source, c.Project, c.Workflow, c.Task, key, c.Command, raw)
		return err
	})
}

func preservedSourceWorkHeld(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow, contextKey string) (bool, error) {
	var held bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_preserved_source_intents WHERE project=? AND workflow=? AND connected=0 AND (context_key='' OR context_key=?))`, project, workflow, contextKey).Scan(&held)
	return held, err
}
