package store

import (
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/provider"
)

type AccountSnapshot struct {
	Provider    string          `json:"provider"`
	Account     string          `json:"account"`
	Plan        string          `json:"plan"`
	Credits     string          `json:"credits"`
	CreditState string          `json:"credit_state"`
	State       provider.State  `json:"state"`
	Windows     []AccountWindow `json:"windows"`
}

type AccountWindow struct {
	Label            string   `json:"label"`
	RemainingPercent *float64 `json:"remaining_percent"`
	ResetsAt         *string  `json:"resets_at"`
	Severity         string   `json:"severity"`
}

func (s *Store) Accounts() ([]AccountSnapshot, error) {
	return readRows(s.db, `SELECT provider,account,state,coalesce(quota->>'plan',''),coalesce(quota->>'credits',''),coalesce(quota->>'credit_state',''),
 (SELECT json_group_array(json_object('label',value->>'label','remaining_percent',100-(value->>'used_percent'),
 'resets_at',nullif(value->>'resets_at','0001-01-01T00:00:00Z'),'severity',value->>'severity')) FROM json_each(quota,'$.windows') WHERE type='object')
 FROM accounts ORDER BY provider,account`, func(r *sql.Rows, account *AccountSnapshot) error {
		var state, windows []byte
		if err := r.Scan(&account.Provider, &account.Account, &state, &account.Plan, &account.Credits, &account.CreditState, &windows); err != nil {
			return err
		}
		if err := json.Unmarshal(state, &account.State); err != nil {
			return err
		}
		return json.Unmarshal(windows, &account.Windows)
	})
}

func (s *Store) DeleteAccount(provider, account string) error {
	_, err := s.exec("DELETE FROM accounts WHERE provider=? AND account=?", provider, account)
	return err
}
