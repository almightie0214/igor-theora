package studio

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

// RoleAccountChoice is a redacted, stored-evidence projection. It does not
// contain principal, credential, quota, or provider authentication material.
type RoleAccountChoice struct {
	ID              AccountID
	Name            string
	Provider        string
	Protocol        string
	CatalogRevision string
	Models          []CatalogModel
	Issue           string
}

type RoleAccountChoices struct {
	Accounts []RoleAccountChoice
	Policy   RolePolicyReference
}

// RoleAccounts reads only the caller's explicit approved subset. Bridge derives
// that subset from trusted host and Crew authority, never from client input.
// No provider observation, refresh, configuration or authentication occurs here.
func (s *Store) RoleAccounts(ctx context.Context, ids []AccountID) (out RoleAccountChoices, err error) {
	out.Accounts = []RoleAccountChoice{}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		policy, e := rotationAt(ctx, tx, "openai", 0)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e == nil {
			out.Policy = RolePolicyReference{ID: policy.Provider, Revision: strconv.FormatUint(policy.Revision, 10)}
		}
		for _, id := range ids {
			a, e := accountAt(ctx, tx, id)
			if errors.Is(e, sql.ErrNoRows) {
				continue
			}
			if e != nil {
				return e
			}
			if !accountEligible(a, admittedRoute{Provider: "openai", Protocol: CodexProtocol}) {
				out.Accounts = append(out.Accounts, RoleAccountChoice{ID: a.ID, Name: a.Spec.Name, Issue: "account_access_denied", Models: []CatalogModel{}})
				continue
			}
			choice, e := storedRoleAccount(ctx, tx, a)
			if e != nil {
				return e
			}
			out.Accounts = append(out.Accounts, choice)
		}
		return nil
	})
	return
}

func storedRoleAccount(ctx context.Context, tx *sql.Tx, a AccountSnapshot) (RoleAccountChoice, error) {
	out := RoleAccountChoice{ID: a.ID, Name: a.Spec.Name, Provider: "openai", Protocol: CodexProtocol, Models: []CatalogModel{}, Issue: "catalog_refresh_required"}
	var revision string
	err := tx.QueryRowContext(ctx, `SELECT revision FROM studio_observations WHERE kind='catalog' AND json_extract(CAST(evidence AS TEXT),'$.Binding.Grant.Account')=? ORDER BY rowid DESC LIMIT 1`, a.ID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	o, err := loadCodexCatalog(ctx, tx, revision)
	if err != nil {
		return out, err
	}
	if o.Scope.Principal != a.PrincipalRef || !freshObservation(o.ObservedAt, time.Now()) || validateObservationBinding(ctx, tx, o.Binding) != nil {
		return out, nil
	}
	out.CatalogRevision, out.Models, out.Issue = o.Revision, o.Models, ""
	return out, nil
}
