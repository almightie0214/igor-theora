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

type PushNotice struct{ Kind, Conversation, Task string }

func (s *Store) PushAfter(after PushCursor) (PushCursor, []PushNotice, error) {
	c, err := s.PushTip()
	if err != nil || c == after {
		return c, nil, err
	}
	notices, err := readRows(s.db, `SELECT kind,conversation_id,'' FROM events
 WHERE id>? AND id<=? AND kind IN ('permission','question') AND role='ask' AND conversation_id IS NOT NULL
 UNION ALL
 SELECT d.kind,coalesce(t.origin_conversation,''),d.task_id FROM decisions d JOIN tasks t ON t.id=d.task_id
 WHERE d.rowid>? AND d.rowid<=? AND d.kind IN ('landing','stop')`, func(r *sql.Rows, n *PushNotice) error {
		return r.Scan(&n.Kind, &n.Conversation, &n.Task)
	}, after.event, c.event, after.decision, c.decision)
	return c, notices, err
}
