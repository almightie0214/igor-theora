package store

import "context"

type DesignAsk struct {
	ChatID    int64
	ChatTitle string
	TurnID    int64
	Kind      string
}

func (s *Store) DesignAsks(ctx context.Context) ([]DesignAsk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.title,q.id,json_extract(q.decision,'$.kind')
		FROM design_chats c JOIN design_turns q ON q.chat_id=c.id
		WHERE q.answer IS NOT NULL AND q.error='' AND `+designChoicePending+`
		AND json_extract(q.decision,'$.kind') IN ('draft','revise') ORDER BY c.id,q.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	asks := make([]DesignAsk, 0)
	for rows.Next() {
		var ask DesignAsk
		if err := rows.Scan(&ask.ChatID, &ask.ChatTitle, &ask.TurnID, &ask.Kind); err != nil {
			return nil, err
		}
		asks = append(asks, ask)
	}
	return asks, rows.Err()
}
