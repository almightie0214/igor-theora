package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func prepareDeveloperLoop(t *testing.T, r flow.Root, repo, head string, refs map[flow.TaskID]ImplementationReference, conflict bool) StructuralGateCommand {
	t.Helper()
	var gate StructuralGateCommand
	for range len(refs) {
		root := candidateTempDir(t)
		q := developerResourceClaim(t, r, "prepare", root)
		m, err := r.ReadClaimMaterial(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		var target string
		if err = json.Unmarshal(m.Inputs["target"].Payload, &target); err != nil || target != head {
			t.Fatal("Prepare lost fixed target head", err)
		}
		var implementation ImplementationReference
		if err = json.Unmarshal(m.Inputs["implementation"].Payload, &implementation); err != nil || implementation != refs[q.Task] {
			t.Fatal("Prepare lost fixed implementation", err)
		}
		c := CandidateCommand{Workspace: WorktreeCommand{Origin: developerOrigin(q), GitRepository: repo, Root: root, BaseCommit: head}, IntegrationBranchRef: strings.TrimSpace(worktreeGit(t, repo, "symbolic-ref", "HEAD")), Implementation: implementation, Strategy: CandidateStrategy}
		c.IntegrationGitTarget = candidateTargetFixture(t, repo, c.IntegrationBranchRef)
		ref, err := PrepareCandidate(context.Background(), c, developerLease(r, q))
		if conflict && q.Task == "A" {
			assertDeveloperConflict(t, r, q, repo, ref, err)
			continue
		}
		if err != nil || q.Task != "B" {
			t.Fatal("clean sibling blocked", err)
		}
		w, err := AllocateWorktree(context.Background(), c.Workspace, developerLease(r, q))
		if err != nil {
			t.Fatal(err)
		}
		gate = StructuralGateCommand{Candidate: ref, Workspace: w}
		developerLoopSettle(t, r, q, "clean", struct{ Candidate CandidateReference }{ref}, nil)
	}
	return gate
}

func assertDeveloperConflict(t *testing.T, r flow.Root, q flow.ExecutionRequest, repo string, ref CandidateReference, err error) {
	t.Helper()
	var failure *PreparationFailure
	if !errors.As(err, &failure) || failure.Evidence.Kind != "integration_conflict" || ref != (CandidateReference{}) {
		t.Fatal("conflict became candidate", err)
	}
	if _, err = ReadPreparationFailureReference(context.Background(), repo, failure.Reference); err != nil {
		t.Fatal(err)
	}
	// Merge completion is observed locally, but its workspace stays quarantined
	// by Studio. This fixture does not authorize reuse or infer remote termination.
	e := failure.Evidence
	normalized := flow.IntegrationConflictEvidence{PreparationRun: q.RunID, IntegrationBranchRef: e.IntegrationBranchRef, Head: e.Head, ImplementationCommit: e.ImplementationCommit, MergeBases: e.MergeBases, Strategy: e.Strategy, Effect: e.Effect, Reference: flow.ConflictReference{Object: failure.Reference.Object, Digest: failure.Reference.Digest}}
	_, _, receipt := developerLoopSettle(t, r, q, "conflict", struct {
		Conflict         PreparationFailureReference
		ConflictEvidence flow.IntegrationConflictEvidence
	}{failure.Reference, normalized}, nil)
	if receipt.Expansion.ParkReason != "integration_conflict" {
		t.Fatal("conflict not parked")
	}
	bundle, err := r.QueryBundle(context.Background(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range bundle.Tasks {
		if task.ID != q.Task {
			continue
		}
		release, err := r.SettleIntegrationReservation(context.Background(), flow.SettleIntegrationReservationCommand{Project: q.Project, CommandID: "release-" + q.RunID, Reservation: q.Integration.Identity, SourceRun: q.RunID, ExpectedRevision: task.Graph.Revision})
		if err != nil || !release.Released {
			t.Fatal("settled conflict kept scheduling ownership", release, err)
		}
	}
}

func developerResourceClaim(t *testing.T, r flow.Root, name string, paths ...string) flow.ExecutionRequest {
	t.Helper()
	b, err := r.QueryBundle(context.Background(), "p", "g", 0)
	if err != nil {
		t.Fatal(err)
	}
	resources := map[flow.NodeID]flow.ExecutionResources{}
	for _, task := range b.Tasks {
		for _, n := range task.Graph.Nodes {
			resources[n.ID] = flow.ExecutionResources{WritePaths: paths, EffectKeys: []string{"fixture-candidate-repository"}}
		}
	}
	c, err := r.Claim(context.Background(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: name + "-" + paths[0], ReplayClass: flow.ReplaySideEffectFree, Resources: resources})
	if err != nil || c.Request == nil {
		t.Fatal("resource claim", c, err)
	}
	return *c.Request
}

func captureDeveloperFix(t *testing.T, r flow.Root, repo, base, root string, q flow.ExecutionRequest) ImplementationReference {
	t.Helper()
	// Assignment/Lane authority is covered by the existing Fix admission fixtures;
	// here the local deterministic executor supplies the new immutable C only.
	port := developerLease(r, q)
	w, err := AllocateWorktree(context.Background(), WorktreeCommand{Origin: developerOrigin(q), GitRepository: repo, Root: root, BaseCommit: base}, port)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, "source.txt", "B\n")
	candidateWrite(t, w.Path, "fixed.txt", "review finding fixed\n")
	candidateCommit(t, w.Path)
	ref, err := CaptureImplementation(context.Background(), ImplementationCommand{Worktree: w, Commit: strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD"))}, port)
	if err != nil {
		t.Fatal(err)
	}
	developerLoopSettle(t, r, q, "fixed", ref, nil)
	return ref
}

type developerReview struct {
	manifest    RunManifest
	packet      *ReviewerPacket
	result      flow.SettleCommand
	application flow.DevelopmentExpansionApplication
	receipt     flow.SettleReceipt
}

func reviewDeveloperLoop(t *testing.T, s *Store, r flow.Root, g StructuralGateCommand, admission AdmissionCommand, outcome flow.DevelopmentOutcome) developerReview {
	t.Helper()
	ctx := context.Background()
	g.Execution = ExecutionScope{Workspace: g.Workspace.Path, Scratch: candidateTempDir(t), Profile: "trusted-local-" + runtime.GOOS, Revision: 1, Platform: runtime.GOOS + "/" + runtime.GOARCH}
	q := developerResourceClaim(t, r, "gate", g.Workspace.Path, g.Execution.Scratch)
	ref := executeDeveloperGate(t, s, r, q, g)
	evidence, err := ReadStructuralGate(ref)
	if err != nil || evidence.Outcome != StructuralGatePass {
		t.Fatal("fresh structural gate", err, evidence.Error)
	}
	binding := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(g.Candidate), Head: evidence.Head, Commit: evidence.Commit, Tree: evidence.Tree, Gate: flow.ReviewGateReference(ref)}
	developerLoopSettle(t, r, q, "gate_passed", flow.ReviewGateEvidence{Binding: binding, Outcome: "pass"}, nil)
	q = developerLoopClaim(t, r, "review-"+ref.Path)
	material, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	var fixedGate flow.ReviewGateEvidence
	if err = json.Unmarshal(material.Inputs["gate"].Payload, &fixedGate); err != nil || fixedGate.Binding != binding {
		t.Fatal("review consumed other gate", err)
	}
	raw, _ := json.Marshal(q)
	var request NodeRunRequest
	if err = json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	m, err := s.AdmitReviewer(ctx, ReviewerCommand{Request: request, Crew: admission.Crew, Budget: admission.Budget, Repository: g.Workspace.GitRepository, Candidate: g.Candidate, Gate: ref, Specification: material.TaskObjective, Acceptance: "preserve source and fix finding", SourcePaths: []string{"source.txt"}, Scratch: candidateTempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	p := m.Admission.Review
	assertDeveloperPacket(t, g.Workspace.GitRepository, material, p, binding)
	verdict := flow.ReviewVerdict{Binding: binding, Verdict: outcome, Findings: []flow.ReviewFinding{}}
	if outcome == flow.DevelopmentChangesRequested {
		verdict.Findings = []flow.ReviewFinding{{ID: "fix", Severity: "P2", Path: "source.txt", StartLine: 1, EndLine: 1, Summary: "Add repair evidence", Detail: "Add fixed.txt without losing the sibling content"}}
	}
	var integration *flow.IntegrationCandidateEvidence
	if outcome == flow.DevelopmentReviewPassed {
		if q.Integration == nil {
			t.Fatal("Review has no target reservation")
		}
		candidate, err := ReadCandidate(ctx, g.Workspace.GitRepository, p.Candidate)
		if err != nil {
			t.Fatal(err)
		}
		integration = &flow.IntegrationCandidateEvidence{Binding: binding, IntegrationGitTargetKey: candidate.IntegrationGitTarget.RepositoryRefKey, IntegrationBranchRef: candidate.IntegrationGitTarget.BranchRef, ImplementationCommit: p.Implementation.Commit, PrepareRun: candidate.Preparation.RunID}
	}
	c, a, receipt := developerLoopSettle(t, r, q, string(outcome), verdict, integration)
	if outcome == flow.DevelopmentReviewPassed && receipt.Expansion.ParkReason != "integration_readiness_required" {
		t.Fatal("review pass escaped publish fence")
	}
	return developerReview{m, p, c, a, receipt}
}

func assertDeveloperPacket(t *testing.T, repo string, material flow.ClaimMaterial, p *ReviewerPacket, binding flow.ReviewBinding) {
	t.Helper()
	var implementation ImplementationReference
	if err := json.Unmarshal(material.Inputs["implementation"].Payload, &implementation); err != nil {
		t.Fatal(err)
	}
	captured, err := ReadImplementation(context.Background(), repo, implementation)
	if err != nil || !reflect.DeepEqual(captured, p.Implementation) {
		t.Fatal("Reviewer packet lost Flow implementation lineage", err)
	}
	got := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(p.Candidate), Head: p.Head, Commit: p.Commit, Tree: p.Tree, Gate: flow.ReviewGateReference(p.Gate)}
	if got != binding {
		t.Fatal("packet is not exact gated candidate")
	}
}

func executeDeveloperGate(t *testing.T, s *Store, r flow.Root, q flow.ExecutionRequest, g StructuralGateCommand) StructuralGateReference {
	t.Helper()
	var err error
	g.GoExecutable, err = exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	g.Execution.ScopeDigest = StructuralGateScopeDigest(g)
	a, err := approveProcessFixture(s, context.Background(), ApprovalCommand{Project: "p", Command: "gate-" + q.RunID, Approver: "fixture-operator", PolicyRevision: "policy", Profile: g.Execution.Profile, ProfileRevision: 1, Platform: g.Execution.Platform, ScopeDigest: g.Execution.ScopeDigest, RiskRevision: ProcessRiskRevision, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(5 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	g.Execution.ApprovalID = a.ID
	// The receipt keeps Prepare provenance; the active Gate claim owns the
	// physical checkout and scratch now. Do not reuse the terminal Prepare lease.
	lease := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if origin != g.Workspace.Origin {
			return ErrConflict
		}
		return r.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
	ref, err := s.ExecuteStructuralGate(context.Background(), g, StructuralGateAuthority{Lease: lease, Current: func(context.Context, ProcessApproval) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
