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
	scope := fmt.Sprintf("%x", flow.TaskIntentDigest(b, t))
	p := &flow.ConflictRepairPolicy{PrerequisiteRecovery: true, ScopeReference: scope, AuthorityReference: authority,
		BudgetReference: "conflict-repairs:" + scope, Allowed: []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictReprepare, flow.ConflictAbandon}}
	raw, _ := json.Marshal(p)
	digest := sha256.Sum256(raw)
	p.PolicyReference = hex.EncodeToString(digest[:])
	return p
}
