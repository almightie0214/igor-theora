package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
)

// FixAssignmentMaterial is the Studio wire projection of the Flow-validated
// fix_assignment. Only trusted composition may supply it after ReadFixAssignment.
// Crew authority and execution scope are resolved separately, never from findings.
type FixAssignmentMaterial struct {
	Mode    string
	Round   uint32
	Lineage struct {
		Project, Goal, Task, SourceRun, PreviousRun, PreviousExecution, FinalizationExecution string
		ImplementationDigest                                                                  [32]byte
	}
	Review       json.RawMessage              `json:",omitempty"`
	Gate         json.RawMessage              `json:",omitempty"`
	Conflict     *FixAssignmentConflictSource `json:",omitempty"`
	Verification string                       `json:",omitempty"`
}

type FixAssignmentConflictSource struct {
	Source, Incident, Notification, AnalysisRun, ProposalArtifact string
	ProposalDigest                                                [32]byte
}

type FixCommand struct {
	Request      WorkExecutionRequest
	Crew         CrewMaterial
	Budget       BudgetSnapshot
	Execution    ExecutionScope
	PreviousLane LaneRef
}

// FixAdmission pins the private continuation and accounting lineage. Its authority
// is minted only by AdmitFix; generic Admit cannot import a caller-supplied scope.
type FixAdmission struct {
	Resumed          bool `json:",omitempty"`
	AssignmentDigest [32]byte
	Mode             string
	PreviousRun      AgentRunID
	PreviousManifest [32]byte
	BudgetIdentity   string
	Checkpoint       ProgressCheckpoint
}

// AdmitFix creates a new manifest, never reopens a terminal Run. Ordinary local
// fixes keep the author's Lane/Crew; isolated fixes and source-free Task recovery
// allocate a new Lane without old private progress. All retain the accepted
// implementation account, with terminal/effect fences rechecked at loop dispatch.
func (s *Store) AdmitFix(ctx context.Context, c FixCommand) (RunManifest, error) {
	assignment, digest, conflict, err := fixAssignmentEvidence(c.Request)
	if err != nil {
		return RunManifest{}, err
	}
	remaining := "Verify every source review finding against current code and acceptance; apply only justified corrections. Submit one disposition per finding: finding, status (applied/rejected/unresolved), and concrete evidence. Preserve completed work. Unresolved findings are remaining work, not completion."
	if conflict {
		remaining = "Resolve the authenticated integration conflict within the assigned scope. Preserve the source implementation and submit a new implementation for fresh Gate and independent Review."
	}
	return s.admitAssignedFix(ctx, c, assignment, digest, remaining)
}

func (s *Store) admitAssignedFix(ctx context.Context, c FixCommand, assignment FixAssignmentMaterial, digest [32]byte, remaining string) (RunManifest, error) {
	previous, err := s.Manifest(ctx, c.PreviousLane, AgentRunID(assignment.Lineage.PreviousRun))
	if err != nil {
		return RunManifest{}, err
	}
	if err = validateFixPredecessor(c, assignment, previous); err != nil {
		return RunManifest{}, err
	}
	if c.Request.FreshRecovery != nil {
		return s.admitRecoveredFix(ctx, c, assignment, digest, remaining, previous)
	}
	if c.Request.ContinuationRun != "" {
		return s.resumeFix(ctx, c, assignment, previous)
	}
	evidence, err := s.fixContinuation(ctx, previous, assignment)
	if err != nil {
		return RunManifest{}, err
	}
	evidence.AssignmentDigest = digest
	lane, err := s.fixLane(ctx, c, assignment, previous)
	if err != nil {
		return RunManifest{}, err
	}
	r := c.Request
	// Caller-provided continuation is never authority for a predecessor checkpoint.
	r.Checkpoint, r.RemainingWork = nil, remaining
	if assignment.Mode == "original_implementer_resume" {
		r.Checkpoint, _ = json.Marshal(evidence.Checkpoint)
	}
	c.Budget.PreviousRun = previous.ID
	return s.admitFixReplacement(ctx, AdmissionCommand{fix: &evidence, Lane: lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &r}, Crew: c.Crew, Budget: c.Budget, Execution: c.Execution, ContextView: fmt.Sprintf("fix-%x", evidence.AssignmentDigest)})
}

func requireFixAdmission(c AdmissionCommand) error {
	r := c.Origin.WorkExecution
	if r != nil && r.Material != nil {
		if _, fix := r.Material.Inputs["assignment"]; fix && c.fix == nil {
			return ErrConflict
		}
	}
	return nil
}

func fixAssignment(r WorkExecutionRequest) (FixAssignmentMaterial, error) {
	a, _, _, err := fixAssignmentEvidence(r)
	return a, err
}

func fixAssignmentEvidence(r WorkExecutionRequest) (FixAssignmentMaterial, [32]byte, bool, error) {
	a, input, err := decodeFixAssignmentEvidence(r)
	if err != nil {
		return a, [32]byte{}, false, ErrConflict
	}
	if err = validateFixInputLineage(r, a); err != nil {
		return a, [32]byte{}, false, ErrConflict
	}
	conflict, err := validateFixAssignmentSource(a)
	if err != nil {
		return a, [32]byte{}, false, ErrConflict
	}
	return a, input.Digest, conflict, nil
}

func decodeFixAssignmentEvidence(r WorkExecutionRequest) (FixAssignmentMaterial, InputMaterial, error) {
	var a FixAssignmentMaterial
	if r.Material == nil || validateFixMaterial(r) != nil {
		return a, InputMaterial{}, ErrConflict
	}
	input, ok := r.Material.Inputs["assignment"]
	if !ok || json.Unmarshal(input.Payload, &a) != nil || a.Round < 2 {
		return a, InputMaterial{}, ErrConflict
	}
	switch a.Mode {
	case "original_implementer_resume", "isolated_fixer":
		return a, input, nil
	default:
		return a, InputMaterial{}, ErrConflict
	}
}

func validateFixAssignmentSource(a FixAssignmentMaterial) (bool, error) {
	if a.Conflict != nil {
		return true, validateConflictFixAssignment(a)
	}
	return false, validateReviewFixAssignment(a)
}

func validateConflictFixAssignment(a FixAssignmentMaterial) error {
	if (len(a.Review) != 0 && string(a.Review) != "null") || (len(a.Gate) != 0 && string(a.Gate) != "null") {
		return ErrConflict
	}
	if a.Verification != "" || !validConflictAssignmentSource(a) {
		return ErrConflict
	}
	return nil
}

func validateReviewFixAssignment(a FixAssignmentMaterial) error {
	review := len(a.Review) != 0 && string(a.Review) != "null"
	gate := len(a.Gate) != 0 && string(a.Gate) != "null"
	if review == gate {
		return ErrConflict
	}
	if a.Verification != "required" {
		return ErrConflict
	}
	return nil
}

// Input lineage binds the assignment to this exact work and implementation;
// validating its wire shape or mode alone does not establish that authority.
func validateFixInputLineage(r WorkExecutionRequest, a FixAssignmentMaterial) error {
	l := a.Lineage
	if l.Project != r.Project || l.Goal != r.Goal || l.Task != r.Task {
		return ErrConflict
	}
	if !validKey(l.SourceRun) || !validKey(l.PreviousRun) {
		return ErrConflict
	}
	if l.ImplementationDigest == [32]byte{} || l.ImplementationDigest != r.Material.Inputs["implementation"].Digest {
		return ErrConflict
	}
	return nil
}

func validateFixMaterial(r WorkExecutionRequest) error {
	return validateTaskMaterial(&r)
}

func validConflictAssignmentSource(a FixAssignmentMaterial) bool {
	c := a.Conflict
	if c == nil || c.ProposalDigest == [32]byte{} || a.Lineage.SourceRun != c.AnalysisRun {
		return false
	}
	for _, value := range []string{c.Source, c.Incident, c.Notification, c.AnalysisRun, c.ProposalArtifact} {
		if !validKey(value) {
			return false
		}
	}
	return true
}

func validateFixPredecessor(c FixCommand, a FixAssignmentMaterial, m RunManifest) error {
	old, next := m.Admission.Origin.WorkExecution, c.Request
	if old == nil || old.Project != next.Project || old.Goal != next.Goal || old.Task != next.Task || old.RunID != a.Lineage.PreviousExecution || old.RunID == next.RunID || old.RunID == a.Lineage.SourceRun || old.WorkUnit == next.WorkUnit || m.Admission.Review != nil {
		return ErrConflict
	}
	if err := fixPredecessorRole(m); err != nil {
		return err
	}
	if a.Mode == "isolated_fixer" {
		return fixCrew(c.Crew, a.Mode)
	}
	if a.Mode == "original_implementer_resume" {
		return validateFixAuthor(c, m)
	}
	return nil
}

func validateFixAuthor(c FixCommand, m RunManifest) error {
	if c.Request.FreshRecovery == nil && c.Execution.Workspace != m.Admission.Execution.Workspace {
		return ErrConflict
	}
	// Artifact authorship remains immutable; Flow may assign another current
	// worker to the same implementation Session under the same Role/output.
	if !continuationCrewAllowed(m, LoopResult{}, c.Crew) {
		return ErrConflict
	}
	return nil
}

func fixPredecessorRole(m RunManifest) error {
	c, err := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return err
	}
	if err := fixCrew(c, "original_implementer_resume"); err == nil {
		return nil
	}
	if m.Admission.Fix != nil {
		return fixCrew(c, "isolated_fixer")
	}
	return ErrConflict
}

func fixCrew(c CrewMaterial, mode string) error {
	var m struct {
		Role     struct{ ID string }
		Agent    struct{ Role string }
		Contract struct{ Role, Content string }
	}
	role := "implementer"
	if mode == "isolated_fixer" {
		role = "fixer"
	}
	if json.Unmarshal([]byte(c.content), &m) != nil || m.Role.ID != role || m.Agent.Role != role || m.Contract.Role != role || sha256.Sum256([]byte(m.Contract.Content)) != c.contractDigest {
		return ErrConflict
	}
	return nil
}

func (s *Store) fixLane(ctx context.Context, c FixCommand, a FixAssignmentMaterial, m RunManifest) (LaneRef, error) {
	if a.Mode == "original_implementer_resume" && c.Request.FreshRecovery == nil {
		command := AdmissionCommand{Lane: m.Admission.Lane, Crew: c.Crew, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &c.Request}}
		if err := s.recoverWorkLane(ctx, &command, m); err != nil {
			return LaneRef{}, err
		}
		return command.Lane, nil
	}
	key := sha256.Sum256([]byte(c.Request.Project + "\x00" + c.Request.RunID))
	room, err := s.CreateRoom(ctx, c.Request.Project, fmt.Sprintf("fix-%x", key))
	if err != nil {
		return LaneRef{}, err
	}
	return s.CreateLane(ctx, room, c.Crew.agent, fmt.Sprintf("%x", c.Crew.contractDigest), "fixer")
}

func (s *Store) fixContinuation(ctx context.Context, m RunManifest, a FixAssignmentMaterial) (out FixAdmission, err error) {
	out = FixAdmission{Mode: a.Mode, PreviousRun: m.ID, PreviousManifest: m.Digest, BudgetIdentity: budgetIdentity(m.Admission)}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := priorBudgetTerminal(ctx, tx, m.ID); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
			return err
		}
		var result LoopResult
		if json.Unmarshal(raw, &result) != nil || result.Run != m.ID || result.ManifestDigest != m.Digest {
			return ErrConflict
		}
		if a.Mode == "original_implementer_resume" {
			out.Checkpoint = result.Progress
		}
		return nil
	})
	return
}
