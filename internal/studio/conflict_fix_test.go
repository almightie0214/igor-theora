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
	_ = json.Unmarshal(c.Request.Material.Inputs["assignment"].Payload, &a)
	proposal := []byte(`{"Version":1,"Action":"repair"}`)
	input := c.Request.Material.Inputs["assignment"]
	input.Payload, input.Digest = proposal, sha256.Sum256(proposal)
	c.Request.Material.Inputs["assignment"] = input
	node := map[string]any{"ID": c.Request.Node, "ConflictRepair": map[string]any{
		"Command":        map[string]any{"Project": "p", "Goal": "g", "Task": "t", "Action": mode, "Digest": [32]byte{9}, "AnalysisRun": a.Lineage.SourceRun, "ProposalDigest": input.Digest, "Assignment": map[string]any{"Mode": mode, "Lineage": a.Lineage}},
		"Implementation": json.RawMessage(`{}`), "ImplementationDigest": a.Lineage.ImplementationDigest,
	}}
	c.Request.Material.Node, _ = json.Marshal(node)
	return s, c, old
}

func TestConflictFixConsumesSealedAssignment(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			_, c, _ := conflictFixFixture(t, mode)
			a, digest, err := conflictFixAssignment(c.Request)
			if err != nil || a.Mode != mode || digest != ([32]byte{9}) {
				t.Fatal("sealed conflict assignment not consumed", a, digest, err)
			}
			if _, err := fixAssignment(c.Request); err == nil {
				t.Fatal("proposal treated as review assignment")
			}
		})
	}
}
