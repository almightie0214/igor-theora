package store

import (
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
	rows, err := s.db.Query(`SELECT provider,account,state,coalesce(quota->>'plan',''),coalesce(quota->>'credits',''),coalesce(quota->>'credit_state',''),
 (SELECT json_group_array(json_object('label',value->>'label','remaining_percent',100-(value->>'used_percent'),
 'resets_at',nullif(value->>'resets_at','0001-01-01T00:00:00Z'),'severity',value->>'severity')) FROM json_each(quota,'$.windows') WHERE type='object')
 FROM accounts ORDER BY provider,account`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AccountSnapshot{}
	for rows.Next() {
		var account AccountSnapshot
		var state, windows []byte
		if err := rows.Scan(&account.Provider, &account.Account, &state, &account.Plan, &account.Credits, &account.CreditState, &windows); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(state, &account.State); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(windows, &account.Windows); err != nil {
			return nil, err
		}
		result = append(result, account)
	}
	return result, rows.Err()
}

func (s *Store) DeleteAccount(provider, account string) error {
	_, err := s.exec("DELETE FROM accounts WHERE provider=? AND account=?", provider, account)
	return err
}
