package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestConflictFixCannotUseReviewAdmission(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	c.Request.Material.Node = json.RawMessage(`{"ID":"fix","ConflictRepair":{}}`)
	if _, err := s.AdmitFix(context.Background(), c); err == nil {
		t.Fatal("conflict bypassed dedicated admission")
	}
}

func TestConflictFixRejectsChangedSealedBindings(t *testing.T) {
	for _, field := range []string{"Action", "Project", "AnalysisRun", "Digest", "ProposalDigest"} {
		t.Run(field, func(t *testing.T) {
			_, c, _ := conflictFixFixture(t, "isolated_fixer")
			var node map[string]any
			_ = json.Unmarshal(c.Request.Material.Node, &node)
			command := node["ConflictRepair"].(map[string]any)["Command"].(map[string]any)
			if field == "Digest" || field == "ProposalDigest" {
				command[field] = [32]byte{}
			} else {
				command[field] = "forged"
			}
			c.Request.Material.Node, _ = json.Marshal(node)
			if _, _, err := conflictFixAssignment(c.Request); err == nil {
				t.Fatal("changed command admitted")
			}
		})
	}
}

func assertConflictParkResume(t *testing.T, s *Store, c ConflictFixCommand, m RunManifest) {
	t.Helper()
	ctx := context.Background()
	var raw []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var parked LoopResult
	if err := json.Unmarshal(raw, &parked); err != nil {
		t.Fatal(err)
	}
	parked.Run, parked.ManifestDigest, parked.Outcome = m.ID, m.Digest, "parked"
	parked.Progress = ProgressCheckpoint{Step: 1, Report: "repair checkpoint"}
	if err := s.saveLoop(ctx, &parked); err != nil {
		t.Fatal(err)
	}
	c.Fix.Request.ContinuationRun = c.Fix.Request.RunID
	c.Fix.Request.RunID = "resumed-fix"
	c.Fix.Request.Checkpoint, _ = json.Marshal(parked.Progress)
	resumed, err := s.AdmitConflictFix(ctx, c)
	if err != nil {
		t.Fatal("conflict park resume", err)
	}
	if resumed.Admission.Lane != m.Admission.Lane || !resumed.Admission.Fix.Resumed || resumed.Admission.Fix.PreviousRun != m.ID {
		t.Fatal("lost repair checkpoint lineage")
	}
}

func TestConflictFixWorkspaceAndEffectFences(t *testing.T) {
	candidate, port, implementation := candidateFixture(t, "conflict")
	s, c, old, terminal := conflictGitAdmission(t, "original_implementer_resume", implementation, []byte(`{"proposal":"repair"}`))
	c.Workspace, c.Lease = implementation.Worktree, port
	bad := c
	bad.Lease = WorktreeLeasePort{}
	if _, err := s.AdmitConflictFix(context.Background(), bad); err == nil {
		t.Fatal("missing current lease")
	}
	bad = c
	bad.Workspace.Owner = "forged"
	if _, err := s.AdmitConflictFix(context.Background(), bad); err == nil {
		t.Fatal("forged ownership")
	}
	bad = c
	bad.Fix.Crew = fixTestCrew(t, c.Fix.Crew, "reviewer")
	if _, err := s.AdmitConflictFix(context.Background(), bad); err == nil {
		t.Fatal("reviewer became resolver")
	}
	if _, err := CaptureConflictImplementation(context.Background(), c, candidate.Workspace.BaseCommit); err == nil {
		t.Fatal("unrelated commit captured")
	}
	terminal.Budget.UnsettledEffects = []string{"unknown-repair-effect"}
	raw, _ := json.Marshal(terminal)
	if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitConflictFix(context.Background(), c); err == nil {
		t.Fatal("unknown predecessor effect discarded")
	}
}
