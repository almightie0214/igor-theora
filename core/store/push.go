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
