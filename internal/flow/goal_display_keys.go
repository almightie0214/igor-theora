package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"strconv"
)

// Display aliases never replace Goal IDs, graph digests or command identities.
// First publish sequence is durable and append-only, so later goals, revisions,
// filtering and restarts cannot renumber existing aliases. Prefix collisions
// are resolved in registration order within this Flow store.
func goalDisplayKeys(ctx context.Context, tx *sql.Tx, project ProjectKey) (map[GoalID]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT e.project,e.entity_id,MIN(e.sequence) AS first_publish
 FROM flow_events e JOIN flow_goals g ON g.project=e.project AND g.id=e.entity_id
 WHERE CASE WHEN json_valid(CAST(e.evidence AS TEXT)) THEN json_extract(CAST(e.evidence AS TEXT),'$.GoalID')=g.id ELSE 0 END
 GROUP BY e.project,e.entity_id ORDER BY first_publish`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prefixes, used := map[ProjectKey]string{}, map[string]bool{}
	counts, keys := map[ProjectKey]int{}, map[GoalID]string{}
	for rows.Next() {
		var p ProjectKey
		var goal GoalID
		var first int64
		if err := rows.Scan(&p, &goal, &first); err != nil {
			return nil, err
		}
		prefix, exists := prefixes[p]
		if !exists {
			prefix = availableGoalPrefix(p, used)
			prefixes[p] = prefix
			if prefix != "" {
				used[prefix] = true
			}
		}
		counts[p]++
		if p == project && prefix != "" {
			keys[goal] = prefix + strconv.Itoa(counts[p])
		}
	}
	return keys, rows.Err()
}

func availableGoalPrefix(project ProjectKey, used map[string]bool) string {
	const capacity = 26 * 26 * 26
	sum := sha256.Sum256([]byte(project))
	start := int(binary.BigEndian.Uint32(sum[:4]) % capacity)
	for offset := 0; offset < capacity; offset++ {
		n := (start + offset) % capacity
		prefix := string([]byte{byte('A' + n/676), byte('A' + n/26%26), byte('A' + n%26)})
		if !used[prefix] {
			return prefix
		}
	}
	// Exhausting the finite display namespace must not break execution queries.
	// The UI retains the canonical key when no short alias can be assigned.
	return ""
}
