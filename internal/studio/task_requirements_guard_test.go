package studio

import (
	"encoding/json"
	"errors"
	"testing"
)

func settledRequirementsRecovery(t *testing.T) (*Store, RunManifest, RunManifest, LoopResult, CrewMaterial) {
	t.Helper()
	s, fix, old, original := fixFixture(t, "original_implementer_resume")
	c := recoveryCommand(t, old, fix.Crew)
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = fresh.ID, fresh.Digest, "budget_exhausted"
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	return s, old, fresh, original, fix.Crew
}

func TestTaskRequirementsBoundaryGroupsMovedAccountHeadAndRepeatedAdmission(t *testing.T) {
	s, old, fresh, original, crew := settledRequirementsRecovery(t)
	sources := []WorkRecoveryBinding{recoveryBinding(*old.Admission.Origin.WorkExecution), recoveryBinding(*fresh.Admission.Origin.WorkExecution)}
	var group WorkRecoveryBinding
	err := s.WithTaskRequirementsBoundary(t.Context(), sources, func(groups []WorkRecoveryBinding) error {
		if len(groups) != 1 {
			t.Fatalf("shared account split: %+v", groups)
		}
		group = groups[0]
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(group.Sources) != 2 {
		t.Fatal(group)
	}
	c := recoveryCommand(t, fresh, crew)
	c.Origin.WorkExecution.WorkUnit = "second-amended-work"
	c.Origin.WorkExecution.RunID = "second-amended-run"
	c.Origin.WorkExecution.Material.WorkUnit = json.RawMessage(`{"ID":"second-amended-work"}`)
	c.Origin.WorkExecution.FreshRecovery = &group
	prepareFreshRecoverySession(t, s, &c)
	second, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: second.ID, Lane: second.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	if result.Budget.Identity != original.Budget.Identity || result.Budget.InputTokens != 123 {
		t.Fatal("cost reset", result.Budget)
	}
}

func TestTaskRequirementsBoundaryDoesNotMergeDistinctAccountFamilies(t *testing.T) {
	s, old, fresh, _, crew := settledRequirementsRecovery(t)
	// A separate admitted Review work has its own account, even if Flow's material
	// SourceWork later points to the same implementation/planning ancestor.
	c := recoveryCommand(t, fresh, crew)
	c.Origin.WorkExecution.FreshRecovery = nil
	c.Budget.PreviousRun = ""
	c.Origin.WorkExecution.WorkUnit = "independent-review"
	c.Origin.WorkExecution.RunID = "independent-review-run"
	c.Origin.WorkExecution.Material.WorkUnit = json.RawMessage(`{"ID":"independent-review"}`)
	c.Origin.WorkExecution.SessionPurpose = "review:independent"
	c.Crew = fixTestCrew(t, crew, "reviewer")
	prepareFreshRecoverySession(t, s, &c)
	review, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: review.ID, Lane: review.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = review.ID, review.Digest, "work_blocked"
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	sources := []WorkRecoveryBinding{recoveryBinding(*old.Admission.Origin.WorkExecution), recoveryBinding(*fresh.Admission.Origin.WorkExecution), recoveryBinding(*review.Admission.Origin.WorkExecution)}
	err = s.WithTaskRequirementsBoundary(t.Context(), sources, func(groups []WorkRecoveryBinding) error {
		if len(groups) != 2 {
			t.Fatalf("distinct accounts merged: %+v", groups)
		}
		for _, group := range groups {
			if group.SourceWorkUnit == "independent-review" && len(group.Sources) != 1 {
				t.Fatal("Review inherited implementation account")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTaskRequirementsBoundaryRetainsUnknownEffectBlocker(t *testing.T) {
	s, old, fresh, _, _ := settledRequirementsRecovery(t)
	sources := []WorkRecoveryBinding{recoveryBinding(*old.Admission.Origin.WorkExecution), recoveryBinding(*fresh.Admission.Origin.WorkExecution)}
	if err := damageRecoverySource(s, AdmissionCommand{}, old, LoopResult{}, "pending-dispatch"); err != nil {
		t.Fatal(err)
	}
	err := s.WithTaskRequirementsBoundary(t.Context(), sources, func([]WorkRecoveryBinding) error { t.Fatal("unknown effect reached commit"); return nil })
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestTaskRequirementsBoundaryParkedReviewerCandidateAndRepeatedAccount(t *testing.T) {
	s, base := reviewerFixture(t)
	firstCommand, _ := reviewerRecoveryCommand(t, s, base, "charged-review")
	first, err := s.AdmitReviewer(t.Context(), firstCommand)
	if err != nil {
		t.Fatal(err)
	}
	assertReviewerPacket(t, firstCommand, first.Admission.Review)
	loop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	parkRecoveryReviewer(t, s, first, loop, 61)
	original := firstCommand.Request.FreshRecovery
	source := *original
	current := recoveryBinding(firstCommand.Request)
	err = s.WithTaskRequirementsBoundary(t.Context(), []WorkRecoveryBinding{source, current}, func(groups []WorkRecoveryBinding) error {
		if len(groups) != 1 {
			t.Fatal(groups)
		}
		firstCommand.Request.FreshRecovery = &groups[0]
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	setWorkIdentity(t, &firstCommand.Request, "requirements-review-again")
	firstCommand.Request.RunID = "requirements-review-again-run"
	prepareFreshRecoverySession(t, s, &AdmissionCommand{Origin: ExecutionOrigin{WorkExecution: &firstCommand.Request}})
	second, err := s.AdmitReviewer(t.Context(), firstCommand)
	if err != nil {
		t.Fatal(err)
	}
	assertReviewerPacket(t, firstCommand, second.Admission.Review)
	secondLoop, _, err := s.beginLoop(t.Context(), LoopCommand{Run: second.ID, Lane: second.Admission.Lane})
	if err != nil || secondLoop.Budget.InputTokens != 61 {
		t.Fatal(secondLoop, err)
	}
}
