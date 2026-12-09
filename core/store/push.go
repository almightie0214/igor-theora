package store

import "database/sql"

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
	return readRows(s.db, "SELECT endpoint,origin,created_at FROM push_subscriptions", func(r *sql.Rows, sub *PushSubscription) error {
		return r.Scan(&sub.Endpoint, &sub.Origin, &sub.CreatedAt)
	})
}

type PushCursor struct {
	decision, event int64
}

func (s *Store) PushTip() (PushCursor, error) {
	var c PushCursor
	err := s.db.QueryRow("SELECT (SELECT coalesce(max(seq),0) FROM sqlite_sequence WHERE name='decisions'), (SELECT coalesce(max(seq),0) FROM sqlite_sequence WHERE name='events')").Scan(&c.decision, &c.event)
	return c, err
}

func (s *Store) PushAfter(after PushCursor) (PushCursor, bool, error) {
	var c PushCursor
	var send bool
	err := s.db.QueryRow(`SELECT d,e,
        EXISTS(SELECT 1 FROM decisions WHERE rowid>?1 AND kind IN ('landing','stop')) OR
        EXISTS(SELECT 1 FROM events WHERE id>?2 AND kind IN ('permission','question') AND role='ask' AND conversation_id IS NOT NULL)
        FROM (SELECT coalesce(max(seq),0) d FROM sqlite_sequence WHERE name='decisions'), (SELECT coalesce(max(seq),0) e FROM sqlite_sequence WHERE name='events')`, after.decision, after.event).Scan(&c.decision, &c.event, &send)
	return c, send, err
}
