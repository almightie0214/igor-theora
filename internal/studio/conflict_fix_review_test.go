package studio

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func assertConflictIndependentReview(t *testing.T, s *Store, c ConflictFixCommand, candidate CandidateCommand, ref CandidateReference, resolver RunManifest) {
	t.Helper()
	requireStructuralGateCheckerExecution(t)
	ctx := context.Background()
	w, err := AllocateWorktree(ctx, candidate.Workspace, c.Lease)
	if err != nil {
		t.Fatal(err)
	}
	goExe, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	g := StructuralGateCommand{Candidate: ref, Workspace: w, GoExecutable: goExe, Execution: ExecutionScope{Workspace: w.Path, Scratch: candidateTempDir(t), Profile: "trusted-local-" + runtime.GOOS, Revision: 1, Platform: runtime.GOOS + "/" + runtime.GOARCH}}
	g.Execution.ScopeDigest = StructuralGateScopeDigest(g)
	approval, err := approveProcessFixture(s, ctx, ApprovalCommand{Project: w.Origin.Project, Command: "repair-gate", Approver: "operator", PolicyRevision: "policy", Profile: g.Execution.Profile, ProfileRevision: 1, Platform: g.Execution.Platform, ScopeDigest: g.Execution.ScopeDigest, RiskRevision: ProcessRiskRevision, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	g.Execution.ApprovalID = approval.ID
	gate, err := s.ExecuteStructuralGate(ctx, g, StructuralGateAuthority{Lease: c.Lease, Current: func(context.Context, ProcessApproval) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	report, err := ReadStructuralGate(gate)
	if err != nil || report.Outcome != StructuralGatePass {
		t.Fatal("repair gate failed", err, report.Error)
	}
	q := c.Fix.Request
	q.Node, q.RunID = "review", "review-run"
	q.Checkpoint = []byte("resolver-private-checkpoint")
	reviewer, err := s.AdmitReviewer(ctx, ReviewerCommand{Request: q, Crew: fixTestCrew(t, c.Fix.Crew, "reviewer"), Budget: BudgetSnapshot{Source: "review-policy"}, Repository: w.GitRepository, Candidate: ref, Gate: gate, Specification: "resolve integration conflict", Acceptance: "preserve target and implementation", SourcePaths: []string{"source.txt"}, Scratch: candidateTempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	if reviewer.Admission.Lane == resolver.Admission.Lane || reviewer.Admission.Review.Tree != report.Tree || reviewer.Admission.Review.Implementation.Provenance.RunID != c.Fix.Request.RunID {
		t.Fatal("review isolation or binding lost")
	}
	var view ContextView
	if err = s.composeProtected(ctx, ContextCommand{Lane: reviewer.Admission.Lane, Run: reviewer.ID}, reviewer, &view); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view.messages)
	if strings.Contains(string(raw), "private resolver context") || strings.Contains(string(raw), "resolver-private-checkpoint") {
		t.Fatal("resolver private context leaked")
	}
}
