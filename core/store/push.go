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

type PushCursor struct {
	decision, event int64
}

func (s *Store) PushTip() (PushCursor, error) {
	var c PushCursor
	err := s.db.QueryRow("SELECT (SELECT coalesce(max(rowid),0) FROM decisions), (SELECT coalesce(max(id),0) FROM events)").Scan(&c.decision, &c.event)
	return c, err
}

func (s *Store) PushAfter(after PushCursor) (PushCursor, bool, error) {
	var c PushCursor
	var send bool
	err := s.db.QueryRow(`SELECT d,e,
        EXISTS(SELECT 1 FROM decisions WHERE rowid>?1 AND kind IN ('landing','stop')) OR
        EXISTS(SELECT 1 FROM events WHERE id>?2 AND kind='permission' AND role='ask' AND conversation_id IS NOT NULL)
        FROM (SELECT coalesce(max(rowid),0) d FROM decisions), (SELECT coalesce(max(id),0) e FROM events)`, after.decision, after.event).Scan(&c.decision, &c.event, &send)
	return c, send, err
}
