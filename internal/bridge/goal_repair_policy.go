package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// This declares a bounded policy for new work. Its references are not grants:
// Flow scope and the exact initial Task delegation must separately authorize it.
func authorRepairPolicy(b flow.GoalBundle, t flow.Task, authority string) *flow.ConflictRepairPolicy {
	rounds := t.Graph.Development.Policy.MaxRounds
	if rounds < 2 {
		return nil
	}
	scope := fmt.Sprintf("%x", flow.TaskIntentDigest(b, t))
	p := &flow.ConflictRepairPolicy{PrerequisiteRecovery: true, ScopeReference: scope, AuthorityReference: authority, MaxRepairs: rounds - 1,
		BudgetReference: fmt.Sprintf("conflict-repairs:%s:%d", scope, rounds-1), Allowed: []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictReprepare}}
	raw, _ := json.Marshal(p)
	digest := sha256.Sum256(raw)
	p.PolicyReference = hex.EncodeToString(digest[:])
	return p
}
