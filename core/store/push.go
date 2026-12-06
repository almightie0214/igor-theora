package store

type PushSubscription struct {
	Endpoint, Origin, CreatedAt string
}

func (s *Store) SubscribePush(endpoint, origin string) error {
	_, err := s.db.Exec(`INSERT INTO push_subscriptions(endpoint,origin,created_at) VALUES(?,?,?)
		ON CONFLICT(endpoint) DO UPDATE SET origin=excluded.origin,created_at=excluded.created_at`, endpoint, origin, stamp())
	return err
}

// A delayed expiry response only removes the registration that was sent.
func (s *Store) UnsubscribePush(endpoint, createdAt string) error {
	_, err := s.db.Exec("DELETE FROM push_subscriptions WHERE endpoint=? AND (?='' OR created_at=?)", endpoint, createdAt, createdAt)
	return err
}

func (s *Store) PushSubscriptions() ([]PushSubscription, error) {
	rows, err := s.db.Query("SELECT endpoint,origin,created_at FROM push_subscriptions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var subs []PushSubscription
	for rows.Next() {
		var sub PushSubscription
		if err := rows.Scan(&sub.Endpoint, &sub.Origin, &sub.CreatedAt); err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	return subs, rows.Err()
}

func (s *Store) LastDecisionID() (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT coalesce(max(rowid),0) FROM decisions").Scan(&id)
	return id, err
}

func (s *Store) PushDecisionsAfter(after int64) (int64, bool, error) {
	var id int64
	var send bool
	err := s.db.QueryRow(`SELECT coalesce(max(rowid),?), coalesce(max(kind IN ('landing','stop')),0)
		FROM decisions WHERE rowid>?`, after, after).Scan(&id, &send)
	return id, send, err
}
