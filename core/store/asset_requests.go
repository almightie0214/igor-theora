package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

type PendingAssetRequest struct {
	RunID   int64
	Ref     graph.TaskRef
	Payload string
	Results []string
}

// Select requests before reading their notes, so old completed runs do not load model events.
func (s *Store) PendingAssetRequests(ctx context.Context) ([]PendingAssetRequest, error) {
	rows, err := s.db.QueryContext(ctx, `WITH requests AS MATERIALIZED (
 SELECT e.seq,e.run_id,r.goal_id,r.task_id,e.payload,
   json_extract(e.payload,'$.asset_request.manifest') AS manifest
 FROM events e JOIN runs r ON r.id=e.run_id
 JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE e.kind='note' AND t.status='done' AND r.attempt=t.attempt
 AND CASE WHEN json_valid(e.payload) THEN
   json_type(e.payload,'$.asset_request')='object'
   AND json_extract(e.payload,'$.asset_request.commit')=t.merged_commit
   AND json_type(e.payload,'$.asset_request.manifest')='text'
   ELSE 0 END
), valid_requests AS MATERIALIZED (
 SELECT * FROM requests WHERE CASE WHEN json_valid(manifest) THEN json_type(manifest)='array' ELSE 0 END
), notes AS MATERIALIZED (
 SELECT DISTINCT e.seq,e.run_id,e.payload FROM valid_requests q
 JOIN events e ON e.run_id=q.run_id AND e.kind='note'
 WHERE CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.asset_result')='object' ELSE 0 END
), pending AS MATERIALIZED (
 SELECT q.* FROM valid_requests q WHERE EXISTS (
   SELECT 1 FROM json_each(q.manifest) item WHERE NOT EXISTS (
     SELECT 1 FROM notes n WHERE n.run_id=q.run_id
     AND json_type(n.payload,'$.asset_result.index')='integer'
     AND json_extract(n.payload,'$.asset_result.index')=item.key
     AND json_extract(n.payload,'$.asset_result.status') IN ('published','conflict')
   )
 )
)
SELECT p.seq,p.run_id,p.goal_id,p.task_id,p.payload,n.payload
FROM pending p LEFT JOIN notes n ON n.run_id=p.run_id ORDER BY p.seq,n.seq`)
	if err != nil {
		return nil, fmt.Errorf("query pending asset requests: %w", err)
	}
	defer rows.Close()
	var requests []PendingAssetRequest
	var previous int64
	for rows.Next() {
		var seq int64
		var request PendingAssetRequest
		var result sql.NullString
		if err := rows.Scan(&seq, &request.RunID, &request.Ref.GoalID, &request.Ref.ID, &request.Payload, &result); err != nil {
			return nil, fmt.Errorf("read pending asset request: %w", err)
		}
		if len(requests) == 0 || previous != seq {
			requests = append(requests, request)
			previous = seq
		}
		if result.Valid {
			last := &requests[len(requests)-1]
			last.Results = append(last.Results, result.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pending asset requests: %w", err)
	}
	return requests, nil
}
