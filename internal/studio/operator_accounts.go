package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// OperatorAccount omits grant and raw provider identity; Usage is a cached, redacted view. Workspace is an
// opaque verified principal/workspace binding, not a provider display name.
type OperatorAccount struct {
	Usage              *OperatorAccountUsage `json:",omitempty"`
	ID                 AccountID
	Revision           uint64
	Name               string
	Provider           string
	Auth               AuthState
	Workspace          string
	QuotaGroup         string `json:",omitempty"`
	Active             bool
	Priority           int
	CredentialRevision string
}

type OperatorAccountCommand struct {
	Command          string
	ID               AccountID
	ExpectedRevision uint64
	Name             string
}

func operatorAccount(a AccountSnapshot) OperatorAccount {
	return OperatorAccount{ID: a.ID, Revision: a.Revision, Name: a.Spec.Name, Provider: a.Spec.Provider, Auth: a.Spec.Auth, Workspace: a.PrincipalRef, QuotaGroup: a.Spec.QuotaGroup, Active: a.Spec.Active, Priority: a.Spec.Priority, CredentialRevision: a.CredentialRevision}
}

// CreateOAuthAccount creates only an inactive, unconfigured login target. No
// model/catalog readiness is inferred from registering an operator account.
func (s *Store) CreateOAuthAccount(ctx context.Context, c OperatorAccountCommand) (OperatorAccount, error) {
	return s.operatorAccountCommand(ctx, c, true)
}

func (s *Store) RenameAccount(ctx context.Context, c OperatorAccountCommand) (OperatorAccount, error) {
	return s.operatorAccountCommand(ctx, c, false)
}

func (s *Store) operatorAccountCommand(ctx context.Context, c OperatorAccountCommand, create bool) (out OperatorAccount, err error) {
	if !validKey(c.Command) || !validKey(c.Name) {
		return out, ErrConflict
	}
	request, _ := json.Marshal(struct {
		Kind    string
		Create  bool
		Command OperatorAccountCommand
	}{"operator-account", create, c})
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		a, found, e := accountReplay(ctx, tx, c.Command, request)
		if e != nil {
			return e
		}
		if found {
			out = operatorAccount(a)
			return nil
		}
		if create {
			if c.ID != "" || c.ExpectedRevision != 0 {
				return ErrConflict
			}
			id, e := newID("account-")
			if e != nil {
				return e
			}
			a = AccountSnapshot{ID: AccountID(id), Revision: 1, ConfigurationRevision: 1, Spec: AccountSpec{Provider: "openai", Auth: AuthRequired}}
		} else {
			a, e = accountAt(ctx, tx, c.ID)
			if e != nil {
				return e
			}
			if a.Revision != c.ExpectedRevision {
				return ErrConflict
			}
			a.Revision++
			a.ConfigurationRevision++
		}
		a.Spec.Name = c.Name
		if e = s.saveAccount(ctx, tx, c.Command, request, a); e != nil {
			return e
		}
		out = operatorAccount(a)
		return nil
	})
	return
}

func (s *Store) OperatorAccounts(ctx context.Context) (out []OperatorAccount, err error) {
	out = []OperatorAccount{}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT snapshot FROM studio_accounts a WHERE revision=(SELECT MAX(revision) FROM studio_accounts b WHERE b.id=a.id) ORDER BY id`)
		if e != nil {
			return e
		}
		defer rows.Close()
		var snapshots []AccountSnapshot
		for rows.Next() {
			var raw []byte
			var a AccountSnapshot
			if e = rows.Scan(&raw); e != nil {
				return e
			}
			if e = json.Unmarshal(raw, &a); e != nil {
				return e
			}
			snapshots = append(snapshots, a)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		if e = rows.Close(); e != nil {
			return e
		}
		for _, a := range snapshots {
			// A projection failure leaves the prior cached usage available.
			_ = s.replayAccountQuotasTx(ctx, tx, a)
			item := operatorAccount(a)
			item.Usage, e = storedOperatorUsage(ctx, tx, a)
			if e != nil {
				return e
			}
			out = append(out, item)
		}
		return nil
	})
	return
}
