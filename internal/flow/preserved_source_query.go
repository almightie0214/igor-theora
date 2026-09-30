package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (r Root) QueryPreservedSourceReconciliation(ctx context.Context, source, command string) (request PreservedSourceCommand, receipt PreservedSourceReconciliationReceipt, found bool, err error) {
	if r.store == nil {
		return request, receipt, false, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var input, output []byte
		e := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_preserved_source_commands WHERE source=? AND command=?`, source, command).Scan(&input, &output)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if e = json.Unmarshal(input, &request); e != nil {
			return e
		}
		if e = json.Unmarshal(output, &receipt); e != nil {
			return e
		}
		found = true
		return nil
	})
	return request, receipt, found, err
}
