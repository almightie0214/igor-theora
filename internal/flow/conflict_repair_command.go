package flow

// ConflictRepairAction is a bounded Maestro request, never a dispatch or publish
// grant. Flow must authenticate all bindings and persist an atomic receipt before
// applying a repair. No application endpoint is enabled by this contract alone.
type ConflictRepairAction string

const (
	ConflictReprepare           ConflictRepairAction = "reprepare"
	ConflictOriginalImplementer ConflictRepairAction = "original_implementer_resume"
	ConflictIsolatedFixer       ConflictRepairAction = "isolated_fixer"
	ConflictPark                ConflictRepairAction = "park"
	ConflictUserDecision        ConflictRepairAction = "user_decision"
)

// ConflictFixAssignment reuses the existing Run/Lane selection and implementation
// lineage contracts without fabricating an accepted ReviewVerdict. SourceRun is
// the accepted Conductor NodeRun here. Flow must bind the previous producer to the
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
	SourceRevision, ExpectedRevision                                     GraphRevision
	Target, ExpectedHead                                                 string
	AnalysisRun, ProposalArtifact                                        string
	ProposalDigest                                                       [32]byte
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	Action                                                               ConflictRepairAction
	Reason                                                               string
	Assignment                                                           *ConflictFixAssignment `json:",omitempty"`
	Digest                                                               [32]byte
}
