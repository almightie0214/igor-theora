package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// AccountLifecycleCommand is operator-only. Disable stops new admission without
// asserting remote cancellation; disconnect additionally disposes secret payloads.
// Reconnect uses BeginCodexLogin and verified activation, not a metadata ready flag.
type AccountLifecycleCommand struct {
	Command          string
	ID               AccountID
	ExpectedRevision uint64
	Action           string
}

func (s *Store) AccountLifecycle(ctx context.Context, c AccountLifecycleCommand) (out OperatorAccount, err error) {
	if !validKey(c.Command) || (c.Action != "disable" && c.Action != "disconnect") {
		return out, ErrConflict
	}
	request, _ := json.Marshal(struct {
		Kind    string
		Command AccountLifecycleCommand
	}{"account-lifecycle-v1", c})
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, found, e := accountReplay(ctx, tx, c.Command, request)
		if e != nil {
			return e
		}
		if found {
			out = operatorAccount(a)
			return nil
		}
		a, e = accountAt(ctx, tx, c.ID)
		if e != nil {
			return e
		}
		if a.Revision != c.ExpectedRevision {
			return ErrConflict
		}
		a.Revision++
		a.ConfigurationRevision++
		a.AuthGeneration++
		a.Spec.Active = false
		if c.Action == "disconnect" {
			a.Spec.Auth = AuthRevoked
			if e = discardAccountPayloads(ctx, tx, a.ID); e != nil {
				return e
			}
		}
		if e = saveAccount(ctx, tx, c.Command, request, a); e != nil {
			return e
		}
		out = operatorAccount(a)
		return nil
	})
	return
}
