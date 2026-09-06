package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// ConfigureOAuthCapacity records an operator concurrency limit, not entitlement
// or Flow availability. It cannot change auth, principal, models or credentials.
func (s *Store) ConfigureOAuthCapacity(ctx context.Context, c OperatorAccountCommand, concurrency uint32) (out OperatorAccount, err error) {
	if !validKey(c.Command) || concurrency == 0 || concurrency > 1000 {
		return out, ErrConflict
	}
	raw, _ := json.Marshal(struct {
		Kind        string
		Command     OperatorAccountCommand
		Concurrency uint32
	}{"oauth-capacity-v1", c, concurrency})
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
		a.Revision++
		a.ConfigurationRevision++
		out = operatorAccount(a)
		return saveAccount(ctx, tx, c.Command, raw, a)
	})
	return
}
