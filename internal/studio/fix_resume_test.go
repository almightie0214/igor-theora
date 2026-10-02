package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestFixResumeUsesParkedRunBudgetAndCheckpoint(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume"} {
		t.Run(mode, func(t *testing.T) {
			s, c, _, _ := fixFixture(t, mode)
			ctx := context.Background()
			first, err := s.AdmitFix(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			result, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
			if err != nil {
				t.Fatal(err)
			}
			result.Run, result.ManifestDigest = first.ID, first.Digest
			result.Outcome = "budget_exhausted"
			result.Progress = ProgressCheckpoint{Step: 1, Report: "Fix checkpoint"}
			result.Budget.Checkpoint, result.Budget.CheckpointRun = result.Progress, first.ID
			if err = s.saveLoop(ctx, &result); err != nil {
				t.Fatal(err)
			}
			c.Request.ContinuationRun = c.Request.RunID
			c.Request.ContextSourceRun, c.Request.WorkspaceSourceRun = c.Request.ContinuationRun, c.Request.ContinuationRun
			c.Request.RunID = "resumed-fix"
			c.Request.Checkpoint, _ = json.Marshal(result.Progress)
			c.Request.BudgetReference = "approved-resume"
			next, err := s.AdmitFix(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if next.Admission.Budget.PreviousRun != first.ID || next.Admission.Lane != first.Admission.Lane {
				t.Fatal("wrong continuation")
			}
			if string(next.Admission.Origin.WorkExecution.Checkpoint) != string(c.Request.Checkpoint) {
				t.Fatal("checkpoint replaced")
			}
			resumed, _, err := s.beginLoop(ctx, LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
			if err != nil {
				t.Fatal(err)
			}
			if resumed.Budget.InputTokens != result.Budget.InputTokens {
				t.Fatal("usage reset")
			}
			if fixContextBudget(next, *resumed.Budget).Checkpoint.Report != "Fix checkpoint" {
				t.Fatal("own checkpoint stripped")
			}
			assertFixResumeRejected(t, s, c)
		})
	}
}

func TestFixSubsequentRoundKeepsImplementationAuthor(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	first, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(ctx, LoopCommand{Run: first.ID, Lane: first.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest = first.ID, first.Digest
	result.Outcome = "completed"
	if err = s.saveLoop(ctx, &result); err != nil {
		t.Fatal(err)
	}
	input := c.Request.Material.Inputs["assignment"]
	a, err := flow.DecodeFixAssignment(input.Payload)
	if err != nil {
		t.Fatal(err)
	}
	a.Lineage.PreviousRun = string(first.ID)
	a.Lineage.PreviousExecution = c.Request.RunID
	a, err = flow.NewFixAssignment(*a.Review, a.Lineage, a.Round+1)
	if err != nil {
		t.Fatal(err)
	}
	input.Payload, _ = json.Marshal(a)
	input.Digest = sha256.Sum256(input.Payload)
	c.Request.Material.Inputs["assignment"] = input
	c.Request.WorkUnit, c.Request.RunID = "fix-round-3", "fix-round-3-run"
	c.Request.Material.WorkUnit = json.RawMessage(`{"ID":"fix-round-3"}`)
	c.PreviousLane = first.Admission.Lane
	next, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if next.Admission.Lane != first.Admission.Lane {
		t.Fatal("local fix lost author lane")
	}
	if _, _, err = s.beginLoop(ctx, LoopCommand{Run: next.ID, Lane: next.Admission.Lane}); err != nil {
		t.Fatal(err)
	}
}
