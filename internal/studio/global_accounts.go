package studio

import (
	"context"
	"database/sql"
)

func globalAccountIDs(ctx context.Context, tx *sql.Tx) ([]AccountID, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT id FROM studio_accounts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []AccountID{}
	for rows.Next() {
		var id AccountID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
