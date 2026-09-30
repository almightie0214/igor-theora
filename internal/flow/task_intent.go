package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// TaskIntentDigest binds initial execution delegation to the user's work,
// independently of routine development graph expansions and execution attempts.
// It reads current owner content and grants no execution or process authority.
func (r Root) TaskIntentDigest(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) ([32]byte, error) {
	b, err := r.QueryBundle(ctx, project, goal, 0)
	if err != nil {
		return [32]byte{}, err
	}
	for _, t := range b.Tasks {
		if t.ID == task {
			return TaskIntentDigest(b, t), nil
		}
	}
	return [32]byte{}, sql.ErrNoRows
}

// TaskIntentDigest is also available while composing a new unpublished Task.
// It identifies the requested work, independently of routine graph revisions.
func TaskIntentDigest(b GoalBundle, t Task) [32]byte {
	raw, _ := json.Marshal([]string{string(b.Project), string(b.ID), string(t.ID), b.Objective, b.Description, t.Objective, t.Description})
	return sha256.Sum256(raw)
}
