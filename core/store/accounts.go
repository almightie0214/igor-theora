package store

import (
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
)

type AccountSnapshot struct {
	Provider       string          `json:"provider"`
	Account        string          `json:"account"`
	OrganizationID string          `json:"organization_id,omitempty"`
	Credits        string          `json:"credits"`
	State          provider.State  `json:"-"`
	Windows        []AccountWindow `json:"windows"`
}

type AccountWindow struct {
	Label            string   `json:"label"`
	RemainingPercent *float64 `json:"remaining_percent"`
	ResetsAt         *string  `json:"resets_at"`
}

func (s *Store) Accounts() ([]AccountSnapshot, error) {
	return readRows(s.db, `SELECT provider,account,state,coalesce(quota->>'organization_id',''),coalesce(quota->>'credits',''),
 (SELECT json_group_array(json_object('label',value->>'label','remaining_percent',100-(value->>'used_percent'),
 'resets_at',nullif(value->>'resets_at','0001-01-01T00:00:00Z'))) FROM json_each(quota,'$.windows') WHERE type='object')
 FROM accounts ORDER BY provider,account`, func(r *sql.Rows, account *AccountSnapshot) error {
		var state, windows []byte
		if err := r.Scan(&account.Provider, &account.Account, &state, &account.OrganizationID, &account.Credits, &windows); err != nil {
			return err
		}
		if err := json.Unmarshal(state, &account.State); err != nil {
			return err
		}
		return json.Unmarshal(windows, &account.Windows)
	})
}

func (s *Store) DeleteAccount(p codex.Provider, account string, last bool) error {
	return s.write(func(tx *sql.Tx) error {
		if last {
			for _, table := range []string{"provider_models", "model_lines"} {
				if _, err := tx.Exec("DELETE FROM "+table+" WHERE provider=?", p.CatalogKey()); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec("DELETE FROM accounts WHERE provider=? AND account=?", p.ID, account)
		return err
	})
}

// Compare the revision in SQL: another process may already have rejected a newer login.
func (s *Store) ClearRejection(provider, account, revision string) error {
	res, err := s.db.Exec(`UPDATE accounts SET state='{}' WHERE provider=? AND account=? AND state<>'{}'
		AND coalesce(state->>'rejected_revision','')=?`, provider, account, revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	return s.written(nil)
}
