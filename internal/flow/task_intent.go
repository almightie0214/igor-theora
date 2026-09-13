package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// TaskIntentDigest binds initial execution delegation to the user's work,
// independently of routine development graph expansions and NodeRun attempts.
// It reads current owner content and grants no execution or process authority.
func (r Root) TaskIntentDigest(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) ([32]byte, error) {
	b, err := r.QueryBundle(ctx, project, goal, 0)
	if err != nil {
		return [32]byte{}, err
	}
	for _, t := range b.Tasks {
		if t.ID == task {
			raw, err := json.Marshal([]string{string(project), string(goal), string(task), b.Objective, b.Description, t.Objective, t.Description})
			if err != nil {
				return [32]byte{}, err
			}
			return sha256.Sum256(raw), nil
		}
	}
	return [32]byte{}, sql.ErrNoRows
}
