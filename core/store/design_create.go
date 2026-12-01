package store

import (
	"context"
	"time"
)

func (s *Store) AddDesignChat(ctx context.Context, at time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO design_chats(title,created_at,updated_at) VALUES('',?,?)`, timestamp(at), timestamp(at))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
