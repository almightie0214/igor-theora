package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestConflictFixCannotUseReviewAdmission(t *testing.T) {
	s, c, _ := conflictFixFixture(t, "original_implementer_resume")
	mutateConflictFixAssignment(t, &c, func(a *FixAssignmentMaterial) {
		a.Review = json.RawMessage(`{"Findings":[]}`)
		a.Verification = "required"
	})
	if _, err := s.AdmitFix(context.Background(), c); err == nil {
		t.Fatal("conflict proposal was accepted as Review authority")
	}
}

func TestConflictFixRejectsChangedSealedBindings(t *testing.T) {
	tests := map[string]func(*FixAssignmentMaterial){
		"mode":                  func(a *FixAssignmentMaterial) { a.Mode = "redesign" },
		"project":               func(a *FixAssignmentMaterial) { a.Lineage.Project = "foreign" },
		"analysis":              func(a *FixAssignmentMaterial) { a.Conflict.AnalysisRun = "other-analysis" },
		"incident":              func(a *FixAssignmentMaterial) { a.Conflict.Incident = "" },
		"notification":          func(a *FixAssignmentMaterial) { a.Conflict.Notification = "" },
		"proposal artifact":     func(a *FixAssignmentMaterial) { a.Conflict.ProposalArtifact = "" },
		"proposal digest":       func(a *FixAssignmentMaterial) { a.Conflict.ProposalDigest = [32]byte{} },
		"implementation digest": func(a *FixAssignmentMaterial) { a.Lineage.ImplementationDigest = [32]byte{} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			_, c, _ := conflictFixFixture(t, "isolated_fixer")
			mutateConflictFixAssignment(t, &c, mutate)
			if _, err := fixAssignment(c.Request); err == nil {
				t.Fatal("unsafe generic conflict assignment admitted")
			}
		})
	}
}

func mutateConflictFixAssignment(t *testing.T, c *FixCommand, mutate func(*FixAssignmentMaterial)) {
	t.Helper()
	input := c.Request.Material.Inputs["assignment"]
	var assignment FixAssignmentMaterial
	if err := json.Unmarshal(input.Payload, &assignment); err != nil {
		t.Fatal(err)
	}
	mutate(&assignment)
	raw, err := json.Marshal(assignment)
	if err != nil {
		t.Fatal(err)
	}
	input.Payload, input.Digest = raw, sha256.Sum256(raw)
	c.Request.Material.Inputs["assignment"] = input
}

func TestConflictFixWorkspaceAndEffectFences(t *testing.T) {
	ctx := context.Background()
	candidate, port, implementation := candidateFixture(t, "conflict")
	s, c, old, terminal := conflictGitAdmission(t, "original_implementer_resume", implementation, []byte(`{"proposal":"repair"}`))
	c.Workspace, c.Lease = implementation.Worktree, port
	badFix := c.Fix
	badFix.Crew = fixTestCrew(t, c.Fix.Crew, "reviewer")
	if _, err := s.AdmitFix(ctx, badFix); err == nil {
		t.Fatal("reviewer became resolver")
	}

	m, err := s.AdmitFix(ctx, c.Fix)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	output := &LoopOutput{Contract: "implementation_result", Summary: "resolved conflict", Reference: "implementation"}
	if err = s.validateCorrectionSubmission(ctx, m.Admission.Lane, m.ID, output); err != nil {
		t.Fatal("conflict source required Review corrections", err)
	}
	result.Run, result.ManifestDigest, result.Outcome, result.Output = m.ID, m.Digest, "completed", output
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	command := ImplementationCommand{Worktree: c.Workspace, Commit: implementation.Commit, SourceAgentRun: m.ID, Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-fix", Epoch: c.Fix.Request.Epoch}}
	if _, err = s.CaptureFixImplementation(ctx, m, c.Workspace, command, WorktreeLeasePort{}); err == nil {
		t.Fatal("missing current lease")
	}
	badWorkspace := c.Workspace
	badWorkspace.Owner = "forged"
	badCommand := command
	badCommand.Worktree = badWorkspace
	if _, err = s.CaptureFixImplementation(ctx, m, badWorkspace, badCommand, c.Lease); err == nil {
		t.Fatal("forged ownership")
	}
	badManifest := m
	badManifest.Digest[0]++
	if _, err = s.CaptureFixImplementation(ctx, badManifest, c.Workspace, command, c.Lease); err == nil {
		t.Fatal("stale Fix manifest captured implementation")
	}
	command.Commit = candidate.Workspace.BaseCommit
	if _, err = s.CaptureFixImplementation(ctx, m, c.Workspace, command, c.Lease); err == nil {
		t.Fatal("unrelated commit captured")
	}

	_, freshPort, implementation := candidateFixture(t, "conflict")
	s, c, old, terminal = conflictGitAdmission(t, "original_implementer_resume", implementation, []byte(`{"proposal":"repair"}`))
	c.Workspace, c.Lease = implementation.Worktree, freshPort
	terminal.Budget.UnsettledEffects = []string{"unknown-repair-effect"}
	raw, _ := json.Marshal(terminal)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitFix(ctx, c.Fix); err == nil {
		t.Fatal("unknown predecessor effect discarded")
	}
}
