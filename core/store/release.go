package store

import (
	"context"
	"fmt"
)

// GoalIDsWithPrefix uses a literal, case-sensitive prefix and returns IDs in
// lexical order. An empty prefix selects every work Goal; reserved Goals are hidden.
func (s *Store) GoalIDsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM goals WHERE id NOT IN ('theora-briefer','theora-babysitter') AND substr(id,1,length(?))=? ORDER BY id", prefix, prefix)
	if err != nil {
		return nil, fmt.Errorf("query goal prefix: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read goal prefix: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
