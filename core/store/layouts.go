package store

import "encoding/json"

// Layout reads the tabs a window of this kind was last left with, which only the screen understands.
func (s *Store) Layout(screen string) (json.RawMessage, error) {
	rows, err := jsonRows(s.db, "SELECT body FROM layouts WHERE screen=?", screen)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func (s *Store) SaveLayout(screen string, body json.RawMessage) error {
	_, err := s.exec("INSERT OR REPLACE INTO layouts VALUES(?,?)", screen, string(body))
	return err
}
