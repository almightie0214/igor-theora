package studio

import (
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func conflictFixFixture(t *testing.T, mode string) (*Store, FixCommand, RunManifest) {
	t.Helper()
	s, c, old, _ := fixFixture(t, mode)
	var a FixAssignmentMaterial
	if err := json.Unmarshal(c.Request.Material.Inputs["assignment"].Payload, &a); err != nil {
		t.Fatal(err)
	}
	a.Mode = mode
	a.Lineage.SourceRun = "analysis"
	a.Review = nil
	a.Verification = ""
	a.Conflict = &FixAssignmentConflictSource{Source: "prepare-run", Incident: "incident", Notification: "notification", AnalysisRun: "analysis", ProposalArtifact: "proposal", ProposalDigest: sha256.Sum256([]byte("accepted common proposal"))}
	raw, _ := json.Marshal(a)
	input := c.Request.Material.Inputs["assignment"]
	input.Payload, input.Digest = raw, sha256.Sum256(raw)
	c.Request.Material.Inputs["assignment"] = input
	return s, c, old
}

func TestConflictFixConsumesSealedAssignment(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			_, c, _ := conflictFixFixture(t, mode)
			a, err := fixAssignment(c.Request)
			if err != nil || a.Mode != mode || a.Lineage.SourceRun == "" || a.Lineage.PreviousRun == "" {
				t.Fatal("generic fix assignment did not consume sealed conflict material", a, err)
			}
			if a.Round < 2 || len(a.Review) != 0 || a.Verification != "" || a.Conflict == nil {
				t.Fatal("conflict proposal was interpreted as Review authority", a)
			}
			a.Conflict.ProposalDigest = [32]byte{}
			raw, _ := json.Marshal(a)
			input := c.Request.Material.Inputs["assignment"]
			input.Payload, input.Digest = raw, sha256.Sum256(raw)
			c.Request.Material.Inputs["assignment"] = input
			if _, err := fixAssignment(c.Request); err == nil {
				t.Fatal("invalid conflict assignment fell through to Review assignment parsing")
			}
		})
	}
}
