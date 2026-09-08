package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ReviewerCommand is supplied by trusted Flow/Crew composition, not a Tool.
// Specification/acceptance and source selection come from the authenticated Task;
// Request carries identity only. No private history or arbitrary packet is imported.
// The caller retains the candidate and gate references through review/replay.
type ReviewerCommand struct {
	Request                   NodeRunRequest
	Crew                      CrewMaterial
	Budget                    BudgetSnapshot
	Repository                string
	Candidate                 CandidateReference
	Gate                      StructuralGateReference
	Specification, Acceptance string
	SourcePaths               []string
	Scratch                   string
}

type ReviewerGateReport struct {
	Outcome        StructuralGateOutcome
	PolicyRevision string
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
	ExecutionGuarantee        string
}

const reviewerGuarantee = "broker-read-only: exact Git object reads; no source/scratch writes or Agent processes; scratch is separate host storage, not an OS sandbox; trusted host/operator can still mutate files"

// AdmitReviewer creates a separate deterministic Room/Lane per Flow Review Run.
// Interrupted allocation may leave an empty Room/Lane, never a dispatchable partial
// packet. Admit atomically seals all material and rejects changed replay bytes.
// Provider execution, verdict acceptance and Task completion remain caller-owned.
func (s *Store) AdmitReviewer(ctx context.Context, c ReviewerCommand) (RunManifest, error) {
	p, err := prepareReviewerPacket(ctx, c)
	if err != nil {
		return RunManifest{}, err
	}
	r := c.Request
	if !validKey(r.RunID) || r.RunID == p.Implementation.Provenance.RunID {
		return RunManifest{}, ErrConflict
	}
	key := sha256.Sum256([]byte(r.Project + "\x00" + r.RunID))
	room, err := s.CreateRoom(ctx, r.Project, fmt.Sprintf("review-%x", key))
	if err != nil {
		return RunManifest{}, err
	}
	lane, err := s.CreateLane(ctx, room, c.Crew.agent, fmt.Sprintf("%x", c.Crew.contractDigest), "reviewer")
	if err != nil {
		return RunManifest{}, err
	}
	// Do not preserve graph bodies, input payloads, checkpoints or caller context.
	clean := NodeRunRequest{Project: r.Project, Goal: r.Goal, Task: r.Task, Node: r.Node, RunID: r.RunID, Ordinal: r.Ordinal, Epoch: r.Epoch, ClaimToken: r.ClaimToken, ExecutorKey: r.ExecutorKey, BudgetReference: r.BudgetReference, ReplayClass: r.ReplayClass, Inputs: json.RawMessage(`{}`)}
	node, _ := json.Marshal(struct{ ID string }{r.Node})
	clean.Material = &TaskMaterial{GoalObjective: c.Specification, TaskObjective: c.Specification, Node: node, Inputs: map[string]InputMaterial{}}
	raw, _ := json.Marshal(p)
	scope := ExecutionScope{Workspace: c.Repository, Scratch: c.Scratch, ScopeDigest: sha256.Sum256(raw)}
	return s.Admit(ctx, AdmissionCommand{Lane: lane, Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &clean}, Crew: c.Crew, Budget: c.Budget, Execution: scope, ContextView: fmt.Sprintf("review-%x", scope.ScopeDigest), review: &p})
}

func prepareReviewerPacket(ctx context.Context, c ReviewerCommand) (ReviewerPacket, error) {
	var p ReviewerPacket
	if strings.TrimSpace(c.Specification) == "" || strings.TrimSpace(c.Acceptance) == "" {
		return p, errors.New("review specification and acceptance required")
	}
	contract, err := reviewerCrew(c.Crew)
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
	diff, err := reviewerGit(ctx, c.Repository, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--binary", "--full-index", "--no-renames", a.Head, a.Commit, "--")
	if err != nil {
		return p, err
	}
	sources, err := reviewerSources(ctx, c, a.Tree)
	if err != nil {
		return p, err
	}
	p = ReviewerPacket{Specification: c.Specification, Acceptance: c.Acceptance, RoleContract: contract, Candidate: c.Candidate, Head: a.Head, Commit: a.Commit, Tree: a.Tree, Implementation: implementation, Diff: diff, Sources: sources, Gate: c.Gate, Report: ReviewerGateReport{Outcome: gate.Outcome, PolicyRevision: gate.PolicyRevision, SoftWarnings: gate.SoftWarnings, Stdout: gate.Check.Stdout, Stderr: gate.Check.Stderr, ExitCode: gate.Check.ExitCode}, ExecutionGuarantee: reviewerGuarantee}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > MaxManifestBytes {
		return ReviewerPacket{}, errors.New("review packet exceeds storage bound")
	}
	return p, nil
}

func reviewerLineage(c ReviewerCommand, a CandidateArtifact) error {
	if a.Preparation.Project != c.Request.Project || a.Preparation.Goal != c.Request.Goal || a.Preparation.Task != c.Request.Task || a.Preparation.RunID == c.Request.RunID || c.Crew.project != c.Request.Project {
		return ErrConflict
	}
	return nil
}

func reviewerCrew(c CrewMaterial) (string, error) {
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
		return "", errors.New("Reviewer Crew contract required")
	}
	for _, tool := range m.Tools {
		if tool != "workspace.read" && tool != "workspace.diff" && tool != "review.submit" {
			return "", errors.New("Reviewer Tool authority exceeds read-only policy")
		}
	}
	return m.Contract.Content, nil
}
