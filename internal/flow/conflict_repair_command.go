package flow

// ConflictRepairAction is bounded advice inside a common Investigation plan,
// never a dispatch or publish grant. Flow authenticates all bindings when the
// common Investigation is applied.
type ConflictRepairAction string

const (
	ConflictAbandon             ConflictRepairAction = "abandon"
	ConflictReprepare           ConflictRepairAction = "reprepare"
	ConflictOriginalImplementer ConflictRepairAction = "original_implementer_resume"
	ConflictIsolatedFixer       ConflictRepairAction = "isolated_fixer"
)

// ConflictFixAssignment reuses the existing Run/Lane selection and implementation
// lineage contracts without fabricating an accepted ReviewVerdict. SourceRun is
// the accepted Conductor execution here. Flow must bind the previous producer to the
// conflicted implementation; Studio still validates exact Crew, checkpoint,
// workspace, authority and cumulative usage at admission.
type ConflictFixAssignment struct {
	Mode    FixMode
	Lineage FixLineage
}

// ConflictRepairCommand carries immutable source and current observation fences.
// Digest is SHA-256 of its JSON with CommandID empty and Digest zero. CommandID is
// <incident>/repair/<hex digest>. Consumers must verify it, not trust the field.
// Park/user_decision have no execution authority; Assignment is only for fixes.
type ConflictRepairCommand struct {
	Project                                                              ProjectKey
	Goal                                                                 GoalID
	Task                                                                 TaskID
	CommandID, Incident, Notification                                    string
	SourceWorkflowRun, ExpectedWorkflowRun                               string
	Target, ExpectedHead                                                 string
	AnalysisRun, ProposalArtifact                                        string
	ProposalDigest                                                       [32]byte
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	Action                                                               ConflictRepairAction
	Reason                                                               string
	Assignment                                                           *ConflictFixAssignment `json:",omitempty"`
	Digest                                                               [32]byte
}

func supportedConflictRepairAction(action ConflictRepairAction) bool {
	switch action {
	case ConflictReprepare, ConflictOriginalImplementer, ConflictIsolatedFixer, ConflictAbandon:
		return true
	default:
		return false
	}
}
