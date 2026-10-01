package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// ReviewerCommand is supplied by trusted Flow/Crew composition, not a Tool.
// Specification/acceptance and source selection come from the authenticated Task;
// Request preserves frozen owner material; private history is never injected by default.
// The caller retains the candidate and gate references through review/replay.
type ReviewerCommand struct {
	Request                   WorkExecutionRequest
	Crew                      CrewMaterial
	Budget                    BudgetSnapshot
	Repository                string
	Candidate                 CandidateReference
	Gate                      StructuralGateReference
	Specification, Acceptance string
	SourcePaths               []string
	Scratch                   string
	LearningCandidates        []LearningCandidateReceipt
}

type ReviewerGateReport struct {
	Outcome        StructuralGateOutcome
	PolicyDigest   string
	SoftWarnings   int
	Stdout, Stderr []byte
	ExitCode       int
}

// ReviewerPacket is sealed inside the RunManifest. Repository data is evidence,
// never Role authority; no Lane, checkpoint, approval or self-report is copied.
type ReviewerPacket struct {
	Specification, Acceptance string
	RoleContract              string
	Candidate                 CandidateReference
	Head, Commit, Tree        string
	Implementation            ImplementationArtifact
	Diff                      []byte
	Sources                   map[string][]byte
	Gate                      StructuralGateReference
	Report                    ReviewerGateReport
	LearningCandidates        []ReviewerLearningCandidate `json:",omitempty"`
	Handoff                   *ReviewerHandoff            `json:",omitempty"`
	ExecutionGuarantee        string
}

type ReviewerLearningCandidate struct {
	Receipt        LearningCandidateReceipt
	EvidenceDigest [32]byte
}

const reviewerGuarantee = "broker-read-only: exact Git object reads; no source/scratch writes or Agent processes; scratch is separate host storage, not an OS sandbox; trusted host/operator can still mutate files"

// AdmitReviewer creates a separate deterministic Room/Lane per Flow Review Run.
// Interrupted allocation may leave an empty Room/Lane, never a dispatchable partial
// packet. Admit atomically seals all material and rejects changed replay bytes.
// Provider execution, verdict acceptance and Task completion remain caller-owned.
func (s *Store) AdmitReviewer(ctx context.Context, c ReviewerCommand) (RunManifest, error) {
	request, err := CaptureWorkExecutionRequest(c.Request)
	if err != nil {
		return RunManifest{}, err
	}
	c.Request = request
	if replay, found, err := s.replayReviewer(ctx, c); err != nil || found {
		return replay, err
	}
	p, err := s.prepareReviewerPacket(ctx, c)
	if err != nil {
		return RunManifest{}, err
	}
	r := c.Request
	if !validKey(r.RunID) || r.RunID == p.Implementation.Provenance.RunID {
		return RunManifest{}, ErrConflict
	}
	lane, err := s.reviewerWorkLane(ctx, c)
	if err != nil {
		return RunManifest{}, err
	}
	// Preserve original owner evidence; protectedTaskAdmission chooses the provider projection.
	raw, _ := json.Marshal(p)
	scope := ExecutionScope{Workspace: c.Repository, Scratch: c.Scratch, ScopeDigest: sha256.Sum256(raw)}
	current := func(ctx context.Context, tx *sql.Tx) error {
		return validateReviewerHandoffCurrentTx(ctx, tx, r.Project, p.Handoff)
	}
	return s.continueReviewer(ctx, r, AdmissionCommand{Lane: lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &r}, Crew: c.Crew, Budget: c.Budget, Execution: scope, ContextView: fmt.Sprintf("review-%x", scope.ScopeDigest), review: &p, current: current})
}

func (s *Store) prepareReviewerPacket(ctx context.Context, c ReviewerCommand) (ReviewerPacket, error) {
	var p ReviewerPacket
	if strings.TrimSpace(c.Specification) == "" || strings.TrimSpace(c.Acceptance) == "" {
		return p, errors.New("review specification and acceptance required")
	}
	contract, tools, err := reviewerCrew(c.Crew)
	if err != nil {
		return p, err
	}
	a, err := ReadCandidate(ctx, c.Repository, c.Candidate)
	if err != nil {
		return p, err
	}
	if err = reviewerLineage(c, a); err != nil {
		return p, err
	}
	gate, err := reviewerGate(c, a)
	if err != nil {
		return p, err
	}
	if err = reviewerScratch(ctx, c, gate.Command.Workspace); err != nil {
		return p, err
	}
	implementation, err := ReadImplementation(ctx, c.Repository, a.Implementation)
	if err != nil {
		return p, err
	}
	learning, err := s.reviewerLearningCandidates(ctx, implementation, c.LearningCandidates)
	if err != nil {
		return p, err
	}
	handoff, err := s.reviewerHandoff(ctx, implementation, c.Candidate, a, !slices.Contains(tools, "source.read"))
	if err != nil {
		return p, err
	}
	diff, err := reviewerGit(ctx, c.Repository, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--binary", "--full-index", "--no-renames", a.Head, a.Commit, "--")
	if err != nil {
		return p, err
	}
	sources, err := reviewerSources(ctx, c, a.Tree)
	if err != nil {
		return p, err
	}
	p = ReviewerPacket{Specification: c.Specification, Acceptance: c.Acceptance, RoleContract: contract, Candidate: c.Candidate, Head: a.Head, Commit: a.Commit, Tree: a.Tree, Implementation: implementation, Diff: diff, Sources: sources, Gate: c.Gate, Report: ReviewerGateReport{Outcome: gate.Outcome, PolicyDigest: gate.PolicyDigest, SoftWarnings: gate.SoftWarnings, Stdout: gate.Check.Stdout, Stderr: gate.Check.Stderr, ExitCode: gate.Check.ExitCode}, LearningCandidates: learning, Handoff: handoff, ExecutionGuarantee: reviewerGuarantee}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > MaxManifestBytes {
		return ReviewerPacket{}, errors.New("review packet exceeds storage bound")
	}
	return p, nil
}

func (s *Store) reviewerLearningCandidates(ctx context.Context, implementation ImplementationArtifact, supplied []LearningCandidateReceipt) ([]ReviewerLearningCandidate, error) {
	if len(supplied) == 0 {
		return nil, nil
	}
	expected, err := s.LearningCandidatesForImplementation(ctx, implementation)
	if err != nil {
		return nil, err
	}
	if len(expected) != len(supplied) {
		return nil, ErrConflict
	}
	out := make([]ReviewerLearningCandidate, len(expected))
	for i := range expected {
		if learningCandidateBinding(expected[i]) != learningCandidateBinding(supplied[i]) || !validateLearningReceiptIdentity(supplied[i]) {
			return nil, ErrConflict
		}
		out[i] = ReviewerLearningCandidate{Receipt: supplied[i], EvidenceDigest: LearningEvidenceDigest(supplied[i])}
	}
	return out, nil
}

func reviewerLineage(c ReviewerCommand, a CandidateArtifact) error {
	if a.Preparation.Project != c.Request.Project || a.Preparation.Goal != c.Request.Goal || a.Preparation.Task != c.Request.Task || a.Preparation.RunID == c.Request.RunID || c.Crew.project != c.Request.Project {
		return ErrConflict
	}
	return nil
}

func reviewerCrew(c CrewMaterial) (string, []string, error) {
	var m struct {
		Role     struct{ ID string }
		Agent    struct{ Role string }
		Contract struct {
			Role, Content string
			Digest        [32]byte
		}
		Tools []string
	}
	if json.Unmarshal([]byte(c.content), &m) != nil || m.Role.ID != "reviewer" || m.Agent.Role != "reviewer" || m.Contract.Role != "reviewer" || sha256.Sum256([]byte(m.Contract.Content)) != c.contractDigest {
		return "", nil, errors.New("Reviewer Crew contract required")
	}
	for _, tool := range m.Tools {
		if tool != "context.search" && tool != "source.read" && tool != "workspace.read" && tool != "workspace.diff" && tool != "review.submit" {
			return "", nil, errors.New("Reviewer Tool authority exceeds read-only policy")
		}
	}
	return m.Contract.Content, m.Tools, nil
}

func reviewerWorkExecutionRequest(r WorkExecutionRequest, specification string) WorkExecutionRequest {
	clean := WorkExecutionRequest{Project: r.Project, Goal: r.Goal, Task: r.Task, WorkUnit: r.WorkUnit, RunID: r.RunID, Epoch: r.Epoch, ClaimToken: r.ClaimToken, ExecutorKey: r.ExecutorKey, BudgetReference: r.BudgetReference, ReplayClass: r.ReplayClass, ReplacedRuns: slices.Clone(r.ReplacedRuns), ContinuationRun: r.ContinuationRun, Inputs: json.RawMessage(`{}`)}
	clean.WorkflowRun, clean.WorkUnit, clean.SessionPurpose, clean.ContextSourceRun = r.WorkflowRun, r.WorkUnit, r.SessionPurpose, r.ContextSourceRun
	clean.ContextKey, clean.WorkspaceSourceRun, clean.AccountingSourceRun = r.ContextKey, r.WorkspaceSourceRun, r.AccountingSourceRun
	node, _ := json.Marshal(struct{ ID string }{r.WorkUnit})
	clean.Material = &TaskMaterial{GoalObjective: specification, TaskObjective: specification, WorkUnit: node, Inputs: map[string]InputMaterial{}}
	return clean
}

func (s *Store) replayReviewer(ctx context.Context, c ReviewerCommand) (out RunManifest, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var id AgentRunID
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND work_execution=?`, c.Request.Project, c.Request.RunID).Scan(&id, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if err = decodeManifest(id, raw, &out); err != nil {
			return errors.Join(ErrConflict, err)
		}
		if err = reviewerReplayMatches(c, out.Admission); err != nil {
			return errors.Join(ErrConflict, err)
		}
		return nil
	})
	return out, found, err
}

func reviewerReplayMatches(c ReviewerCommand, old AdmissionSnapshot) error {
	if !reviewerReplayPacketMatches(c, old) {
		return errors.New("reviewer replay packet identity changed")
	}
	if !reviewerReplayAuthorityMatches(c, old) {
		return errors.New("reviewer replay authority changed")
	}
	if !reviewerReplaySourcesMatch(c, old.Review) {
		return errors.New("reviewer replay source set changed")
	}
	return nil
}

func reviewerReplayPacketMatches(c ReviewerCommand, old AdmissionSnapshot) bool {
	contract, _, err := reviewerCrew(c.Crew)
	if err != nil || old.Review == nil || old.Origin.WorkExecution == nil || old.Review.RoleContract != contract || old.Review.Candidate != c.Candidate || old.Review.Gate != c.Gate || old.Review.Specification != c.Specification || old.Review.Acceptance != c.Acceptance {
		return false
	}
	stored := *old.Origin.WorkExecution
	oldRequest, _ := json.Marshal(stored)
	newRequest, _ := json.Marshal(c.Request)
	return reflect.DeepEqual(oldRequest, newRequest)
}

func reviewerReplayAuthorityMatches(c ReviewerCommand, old AdmissionSnapshot) bool {
	continuation := c.Request.ContinuationRun != "" || len(c.Request.ReplacedRuns) != 0
	scratchMatches := old.Execution.Scratch == c.Scratch || continuation
	storedBudget, requestedBudget := old.Budget, c.Budget
	if continuation || old.Recovery != nil {
		storedBudget.PreviousRun, requestedBudget.PreviousRun = "", ""
	}
	if old.CrewDigest != c.Crew.digest || string(old.Crew) != c.Crew.content || old.Execution.Workspace != c.Repository || !scratchMatches || !reflect.DeepEqual(storedBudget, requestedBudget) {
		return false
	}
	return true
}

func reviewerReplaySourcesMatch(c ReviewerCommand, old *ReviewerPacket) bool {
	paths := append([]string(nil), c.SourcePaths...)
	want := make([]string, 0, len(old.Sources))
	for path := range old.Sources {
		want = append(want, path)
	}
	slices.Sort(paths)
	slices.Sort(want)
	if !slices.Equal(paths, want) || len(old.LearningCandidates) != len(c.LearningCandidates) {
		return false
	}
	for i, candidate := range c.LearningCandidates {
		if !reflect.DeepEqual(old.LearningCandidates[i], ReviewerLearningCandidate{Receipt: candidate, EvidenceDigest: LearningEvidenceDigest(candidate)}) {
			return false
		}
	}
	return true
}
