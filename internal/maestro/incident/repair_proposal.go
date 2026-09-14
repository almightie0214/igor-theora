package incident

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

// Decode the Crew contract, but never interpret model prose as scope approval.
// Exact source binding is checked separately from current head/revision fences.
func decodeRepairProposal(item ConflictIncident, out flow.ConflictAnalysisQuery) (crew.RepairProposal, error) {
	var p crew.RepairProposal
	d := json.NewDecoder(bytes.NewReader(out.Proposal.Payload))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return p, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return p, fmt.Errorf("trailing proposal data")
	}
	if err := crew.ValidateRepairProposal(p); err != nil {
		return p, err
	}
	n, e := item.Source, item.Source.Evidence
	if p.SourceNotification != n.Identity || p.ExpectedRevision != item.Command.ExpectedRevision.Revision || p.Target != n.IntegrationGitTargetKey || p.Head != e.Head || p.Implementation != e.ImplementationCommit || !slices.Equal(p.MergeBases, e.MergeBases) || p.EvidenceReference != e.Reference.Object || p.EffectState != e.Effect {
		return p, ErrConflictIncident
	}
	return p, nil
}

func selectRepair(p crew.RepairProposal, item ConflictIncident, a RepairAssessment) (flow.ConflictRepairAction, string) {
	if item.Source.EffectState != "settled" {
		return flow.ConflictPark, "effects_require_reconciliation"
	}
	if action, reason := repairPolicyBlock(a); action != "" {
		return action, reason
	}
	switch p.Action {
	case crew.RepairPark:
		return flow.ConflictPark, "conductor_requested_park"
	case crew.RepairUserDecision:
		return flow.ConflictUserDecision, "conductor_requested_user_decision"
	}
	// A moved head invalidates the old conflict diagnosis, not the Task goal.
	// Reprepare still consumes the existing policy/budget and requires new review.
	if a.Head != item.Source.Evidence.Head {
		return allowedRepair(a, flow.ConflictReprepare)
	}
	return allowedRepair(a, flow.ConflictRepairAction(p.Action))
}
