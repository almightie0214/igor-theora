package incident

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// RepairAssessment is trusted composition input, never Conductor output. The
// caller reads current target head through Studio and current policy/scope,
// authority, cumulative budget and descendant/effect settlement through their
// owners. Missing observations deny repair. References identify existing approved
// policy, not new approvals. Flow revalidates these fences when applying a command.
type RepairAssessment struct {
	Project                                                              flow.ProjectKey
	Goal                                                                 flow.GoalID
	Task                                                                 flow.TaskID
	Notification                                                         string
	Revision                                                             flow.GraphRevision
	Target, Head                                                         string
	EffectsSettled                                                       bool
	BudgetAvailable                                                      bool
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	RemainingRepairs                                                     uint32
	WithinScope                                                          bool
	GoalChange, AuthorityChange, IntegrationPolicyChange, GraphRedesign  bool
	Allowed                                                              []flow.ConflictRepairAction
	Lineage                                                              flow.FixLineage
}

// DecideRepair reads an accepted analysis and current Flow revision, then makes a
// deterministic bounded decision without model calls, graph writes or dispatch.
// Transport/binding failures return errors; semantic safety failures return typed
// park/user_decision commands. It does not resolve the incident. A later sender
// must durably seal the exact command before sending, rather than recompute replay.
func (s *ConflictIncidents) DecideRepair(ctx context.Context, peer ConflictFlow, project flow.ProjectKey, source string, a RepairAssessment) (flow.ConflictRepairCommand, error) {
	item, err := s.Query(ctx, project, source)
	if err != nil {
		return flow.ConflictRepairCommand{}, err
	}
	out, err := s.ObserveAnalysis(ctx, peer, project, source)
	if err != nil {
		return flow.ConflictRepairCommand{}, err
	}
	b, err := peer.QueryBundle(ctx, project, item.Source.Goal, 0)
	if err != nil {
		return flow.ConflictRepairCommand{}, err
	}
	if err := validateRepairObservation(item, out, b, a); err != nil {
		return flow.ConflictRepairCommand{}, err
	}
	c := repairCommand(item, out, a)
	p, err := decodeRepairProposal(item, out)
	if err != nil {
		c.Action, c.Reason = flow.ConflictPark, "invalid_proposal"
	} else {
		c.Action, c.Reason = selectRepair(p, item, a)
	}
	if c.Action == flow.ConflictOriginalImplementer || c.Action == flow.ConflictIsolatedFixer {
		if !validRepairLineage(a.Lineage, item.Source, out.AcceptedRun) {
			c.Action, c.Reason = flow.ConflictPark, "implementation_lineage_unavailable"
		} else {
			c.Assignment = &flow.ConflictFixAssignment{Mode: flow.FixMode(c.Action), Lineage: a.Lineage}
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return flow.ConflictRepairCommand{}, err
	}
	c.Digest = sha256.Sum256(raw)
	c.CommandID = item.Identity + "/repair/" + hex.EncodeToString(c.Digest[:])
	return c, nil
}

func repairCommand(item ConflictIncident, out flow.ConflictAnalysisQuery, a RepairAssessment) flow.ConflictRepairCommand {
	n := item.Source
	return flow.ConflictRepairCommand{Project: n.Project, Goal: n.Goal, Task: n.Task,
		Incident: item.Identity, Notification: n.Identity, SourceRevision: n.Revision,
		ExpectedRevision: a.Revision, Target: a.Target, ExpectedHead: a.Head,
		AnalysisRun: out.AcceptedRun, ProposalArtifact: out.Proposal.Binding.ID, ProposalDigest: out.Proposal.Digest,
		PolicyReference: a.PolicyReference, ScopeReference: a.ScopeReference,
		AuthorityReference: a.AuthorityReference, BudgetReference: a.BudgetReference}
}

func validateRepairObservation(item ConflictIncident, out flow.ConflictAnalysisQuery, b flow.GoalBundle, a RepairAssessment) error {
	n := item.Source
	if a.Project != n.Project || a.Goal != n.Goal || a.Task != n.Task || a.Notification != n.Identity || a.Target != n.IntegrationGitTargetKey {
		return ErrConflictIncident
	}
	if b.Project != n.Project || b.ID != n.Goal || item.Analysis == nil || item.Command == nil || out.Receipt != *item.Analysis {
		return ErrConflictIncident
	}
	if err := validateAcceptedProposal(out); err != nil {
		return err
	}
	return validateRepairGraph(b, a, out.Receipt.Revision)
}

func validateAcceptedProposal(out flow.ConflictAnalysisQuery) error {
	if out.State != flow.NodeSucceeded || out.AcceptedRun == "" || out.Proposal == nil {
		return fmt.Errorf("conflict analysis has no accepted proposal")
	}
	artifact := out.Proposal
	if artifact.Binding.ID == "" || artifact.Binding.Type != "repair_proposal" || artifact.Binding.Version != 1 || sha256.Sum256(artifact.Payload) != artifact.Digest {
		return ErrConflictIncident
	}
	return nil
}

func validateRepairGraph(b flow.GoalBundle, a RepairAssessment, analysisRevision flow.GraphRevision) error {
	for _, task := range b.Tasks {
		if task.ID == a.Task && task.Graph.Revision == a.Revision && a.Revision == analysisRevision && task.Graph.Development != nil && task.Graph.Development.IntegrationGitTargetKey == a.Target {
			return nil
		}
	}
	return flow.ErrRevisionConflict
}

func validRepairLineage(l flow.FixLineage, n flow.IntegrationConflictNotification, analysis string) bool {
	if l.Project != string(n.Project) || l.Goal != string(n.Goal) || l.Task != string(n.Task) || l.SourceRun != analysis || l.ImplementationDigest == [32]byte{} {
		return false
	}
	return strings.TrimSpace(l.PreviousRun) != "" && strings.TrimSpace(l.PreviousNodeRun) != "" && l.PreviousRun != analysis && l.PreviousNodeRun != analysis
}

func repairPolicyBlock(a RepairAssessment) (flow.ConflictRepairAction, string) {
	if !a.EffectsSettled {
		return flow.ConflictPark, "effects_require_reconciliation"
	}
	if a.GraphRedesign {
		return flow.ConflictPark, "graph_redesign_unsupported"
	}
	if a.GoalChange || a.AuthorityChange || a.IntegrationPolicyChange || !a.WithinScope {
		return flow.ConflictUserDecision, "scope_or_authority_approval_required"
	}
	for _, ref := range []string{a.PolicyReference, a.ScopeReference, a.AuthorityReference, a.BudgetReference} {
		if strings.TrimSpace(ref) == "" {
			return flow.ConflictPark, "policy_observation_incomplete"
		}
	}
	if a.RemainingRepairs == 0 {
		return flow.ConflictPark, "repair_budget_exhausted"
	}
	if !a.BudgetAvailable {
		return flow.ConflictPark, "resource_budget_exhausted"
	}
	if !repairHeadKnown(a.Head) {
		return flow.ConflictPark, "current_head_unavailable"
	}
	return "", ""
}

func repairHeadKnown(head string) bool {
	if len(head) != 40 && len(head) != 64 {
		return false
	}
	_, err := hex.DecodeString(head)
	return err == nil && strings.Trim(head, "0") != ""
}

func allowedRepair(a RepairAssessment, action flow.ConflictRepairAction) (flow.ConflictRepairAction, string) {
	if !slices.Contains(a.Allowed, action) {
		return flow.ConflictUserDecision, "repair_not_policy_authorized"
	}
	return action, "policy_authorized"
}
