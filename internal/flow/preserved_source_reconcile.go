package flow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type PreservedSourceReconciliationReceipt struct {
	Source, Command                  string
	ObservationDigest, ReceiptDigest [32]byte
	Released                         []string
}

// ReconcilePreservedSource releases only the exact original operation with its
// durable native confirmation. An absent row, timeout or changed claim fails
// closed and cannot remove any original hold.
func (r Root) ReconcilePreservedSource(ctx context.Context, c PreservedSourceCommand, guard func(context.Context, string) error) (out PreservedSourceReconciliationReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	request, _ := json.Marshal(c)
	var replay bool
	var holds []preservedSourceHold
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_source_commands WHERE source=? AND command=?`, c.Source, c.Command).Scan(&prior, &raw)
		if e == nil {
			if !bytes.Equal(prior, request) {
				return ErrStaleRun
			}
			replay = true
			return json.Unmarshal(raw, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		var path string
		if e = tx.QueryRowContext(ctx, `SELECT path FROM flow_preserved_sources WHERE source=?`, c.Source).Scan(&path); e != nil {
			return e
		}
		if path != c.Path {
			return ErrStaleRun
		}
		rows, e := tx.QueryContext(ctx, `SELECT identity,resources,native,kind FROM flow_preserved_source_holds WHERE source=? AND kind='operation' ORDER BY identity`, c.Source)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var item preservedSourceHold
			var resources []byte
			if e = rows.Scan(&item.Identity, &resources, &item.Native, &item.Kind); e != nil {
				return e
			}
			if e = json.Unmarshal(resources, &item.Resources); e != nil {
				return e
			}
			holds = append(holds, item)
		}
		return rows.Err()
	})
	if err != nil || replay {
		return out, err
	}
	if guard == nil {
		return out, ErrStaleRun
	}
	if err = guard(ctx, c.Path); err != nil {
		return out, err
	}
	if err = verifyPreservedSourceFiles(c); err != nil {
		return out, err
	}
	out = PreservedSourceReconciliationReceipt{Source: c.Source, Command: c.Command, ObservationDigest: c.Digest}
	snapshot, cleanup, err := PreservedSourceNativeSnapshot(ctx, c.Path, r.store.db)
	if err != nil {
		return out, err
	}
	defer cleanup()
	out.Released, err = confirmedPreservedSourceOperations(ctx, snapshot, holds)
	if err != nil {
		return out, err
	}
	if err = verifyPreservedSourceFiles(c); err != nil {
		return out, err
	}
	identity, _ := json.Marshal(out)
	out.ReceiptDigest = sha256.Sum256(identity)
	raw, _ := json.Marshal(out)
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var prior, saved []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_source_commands WHERE source=? AND command=?`, c.Source, c.Command).Scan(&prior, &saved)
		if e == nil {
			if !bytes.Equal(prior, request) {
				return ErrStaleRun
			}
			return json.Unmarshal(saved, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO flow_preserved_source_commands VALUES(?,?,?,?)`, c.Source, c.Command, request, raw); e != nil {
			return e
		}
		for _, id := range out.Released {
			if _, e = tx.ExecContext(ctx, `DELETE FROM flow_preserved_source_holds WHERE source=? AND identity=? AND kind='operation'`, c.Source, id); e != nil {
				return e
			}
		}
		return nil
	})
	return out, err
}

func confirmedPreservedSourceOperations(ctx context.Context, path string, holds []preservedSourceHold) (out []string, err error) {
	db, err := openPreservedFlowSource(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	for _, hold := range holds {
		var state, key string
		var claim, receipt []byte
		err = db.QueryRowContext(ctx, `SELECT o.state,o.effect_key,o.claim,c.receipt_digest FROM flow_execution_operations o LEFT JOIN flow_execution_operation_confirmations c ON c.project=o.project AND c.run_id=o.run_id AND c.operation_id=o.operation_id WHERE 'operation/'||o.project||'/'||o.run_id||'/'||o.operation_id=?`, hold.Identity).Scan(&state, &key, &claim, &receipt)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(claim, hold.Native) || len(hold.Resources.EffectKeys) != 1 || hold.Resources.EffectKeys[0] != key {
			return nil, ErrStaleRun
		}
		if state == "settled" && len(receipt) == 32 && !bytes.Equal(receipt, make([]byte, 32)) {
			out = append(out, hold.Identity)
		}
	}
	return out, nil
}
