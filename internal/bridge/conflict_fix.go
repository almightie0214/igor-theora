package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) conflictFixCommand(q flow.ExecutionRequest, b AgentBinding, request studio.NodeRunRequest, crew studio.CrewMaterial) studio.ConflictFixCommand {
	workspace := *b.RepairWorkspace
	lease := studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != workspace.Origin || path != workspace.Path {
			return studio.ErrConflict
		}
		return a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
	return studio.ConflictFixCommand{Fix: studio.FixCommand{Request: request, Crew: crew, Budget: b.Budget, Execution: b.Execution, PreviousLane: *b.FixPreviousLane}, Workspace: workspace, Lease: lease}
}

// Conflict submissions use the LoopOutput envelope. Reference is a JSON-encoded
// ImplementationReference (Object and Digest), not a path or a Flow Artifact ID.
func conflictSubmittedReference(output flow.ArtifactOutput) (studio.ImplementationReference, error) {
	var envelope studio.LoopOutput
	var ref studio.ImplementationReference
	if output.Digest != sha256.Sum256(output.Payload) || json.Unmarshal(output.Payload, &envelope) != nil {
		return ref, studio.ErrConflict
	}
	if (envelope.Contract != "implementation_result" && envelope.Contract != "revised_artifact") || strings.TrimSpace(envelope.Summary) == "" || envelope.Verdict != "" || envelope.Findings != nil {
		return ref, studio.ErrConflict
	}
	if json.Unmarshal([]byte(envelope.Reference), &ref) != nil || ref.Object == "" || ref.Digest == ([32]byte{}) {
		return ref, studio.ErrConflict
	}
	return ref, nil
}

// A model's submitted reference cannot become a repair Artifact directly. Capture
// the quiescent owned checkout and attach the active Run's provenance, while the
// renewable claim still holds the workspace. Failure leaves repair parked.
func (a *agentRuntime) captureConflictResult(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m studio.RunManifest, c flow.SettleCommand) (flow.SettleCommand, error) {
	if c.Class != "success" || m.Admission.Fix == nil {
		return c, nil
	}
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return c, err
	}
	if material.Node.ConflictRepair == nil {
		return c, nil
	}
	if _, err = a.root.flow.ReadConflictRepair(ctx, q); err != nil {
		return c, err
	}
	if b.RepairWorkspace == nil || b.FixPreviousLane == nil || len(c.Outputs) != 1 {
		return c, studio.ErrConflict
	}
	submitted, err := conflictSubmittedReference(c.Outputs[0])
	if err != nil {
		return c, err
	}
	implementation, err := studio.ReadImplementation(ctx, b.RepairWorkspace.GitRepository, submitted)
	if err != nil {
		return c, err
	}
	crew, err := studio.CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return c, err
	}
	command := a.conflictFixCommand(q, b, *m.Admission.Origin.NodeRun, crew)
	ref, err := studio.CaptureConflictImplementation(ctx, command, implementation.Commit)
	if err != nil {
		return c, err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return c, err
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
	return c, nil
}
