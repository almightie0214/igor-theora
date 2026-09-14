package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ConfigureOAuthOperations changes only operator limits and ordering. Verified
// group/auth/credential binding and existing invocation evidence remain immutable.
func (s *Store) ConfigureOAuthOperations(ctx context.Context, c OperatorAccountCommand, concurrency uint32, priority int) (out OperatorAccount, err error) {
	if !validKey(c.Command) || concurrency == 0 || concurrency > 1000 || priority < -1000000 || priority > 1000000 {
		return out, ErrConflict
	}
	raw, _ := json.Marshal(struct {
		Kind        string
		Command     OperatorAccountCommand
		Concurrency uint32
		Priority    int
	}{"configure_oauth_operations", c, concurrency, priority})
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, found, e := accountReplay(ctx, tx, c.Command, raw)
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
		if a.Revision != c.ExpectedRevision || a.PrincipalRef == "" || a.Spec.Auth != AuthReady || !a.Spec.Active {
			return ErrConflict
		}
		a.Spec.Concurrency = concurrency
		a.Spec.Priority = priority
		a.Revision++
		a.ConfigurationRevision++
		out = operatorAccount(a)
		return saveAccount(ctx, tx, c.Command, raw, a)
	})
	return
}
