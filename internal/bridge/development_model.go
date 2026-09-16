package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) developmentModel(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (flow.SettleCommand, error) {
	stage := b.Development.Stage
	contract, _ := flow.DevelopmentContract(stage)
	b.Output, b.Outcome = contract.Outputs[0], string(contract.Outcomes[0])
	m, workspace, processAuthority, err := a.developmentModelScope(ctx, q, b, material)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	result, executeErr := a.executeCodex(ctx, q, studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, MaxOutputTokens: b.MaxOutputTokens, Progress: b.Progress, ProcessAuthority: processAuthority})
	if errors.Is(executeErr, studio.ErrRunWaiting) {
		return flow.SettleCommand{}, executeErr
	}
	c, err := normalizeAgentResult(q, m, result, b, executeErr)
	if err != nil || c.Class != "success" {
		return c, errors.Join(err, executeErr)
	}
	if stage == flow.DevelopmentReview {
		p := m.Admission.Review
		binding := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(p.Candidate), Gate: flow.ReviewGateReference(p.Gate), Head: p.Head, Commit: p.Commit, Tree: p.Tree}
		verdict, err := developmentVerdict(result.Output, binding)
		if err != nil {
			return c, err
		}
		out, err := developmentSuccess(q, stage, verdict.Verdict, verdict)
		c.Outcome, c.Outputs = out.Outcome, out.Outputs
		return c, err
	}
	err = a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "capture", func() (bool, error) {
		var captureErr error
		c, captureErr = a.captureDevelopmentModel(ctx, q, b, m, workspace, c)
		return captureErr == nil, captureErr
	})
	if err == nil && material.Node.PrerequisiteWork != nil {
		err = attachPrerequisiteResolution(&c, result.Output.Summary)
	}
	return c, err
}

func (a *agentRuntime) captureDevelopmentModel(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m studio.RunManifest, workspace studio.WorktreeReceipt, c flow.SettleCommand) (flow.SettleCommand, error) {
	lease := a.developmentLease(q, workspace.Origin)
	commit, err := studio.CommitImplementation(ctx, workspace, q.RunID, lease)
	if err != nil {
		return c, err
	}
	if b.Development.Stage == flow.DevelopmentFix {
		ref, err := a.captureDevelopmentFix(ctx, m, workspace, commit, lease)
		if err != nil {
			return c, err
		}
		out, err := developmentSuccess(q, b.Development.Stage, flow.DevelopmentFixed, ref)
		c.Outputs = out.Outputs
		return c, err
	}
	if b.ImplementationPrevious != nil || q.ContinuationRun != "" || workspace.Origin.RunID != q.RunID {
		ref, err := a.store.CaptureContinuedImplementation(ctx, m, workspace, commit, lease)
		if err != nil {
			return c, err
		}
		out, err := developmentSuccess(q, b.Development.Stage, flow.DevelopmentImplemented, ref)
		c.Outputs = out.Outputs
		return c, err
	}
	output, err := captureModelImplementation(ctx, q, m, workspace, commit, lease)
	if err != nil {
		return c, err
	}
	c.Outputs = []flow.ArtifactOutput{output}
	return c, nil
}

func (a *agentRuntime) developmentWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (studio.WorktreeReceipt, error) {
	var workspace studio.WorktreeReceipt
	err := a.withDevelopmentEffect(ctx, q, b.Development.GitRepository, "workspace", func() (bool, error) {
		var err error
		workspace, err = a.prepareDevelopmentWorkspace(ctx, q, b, m)
		return err == nil, err
	})
	return workspace, err
}

func (a *agentRuntime) prepareDevelopmentWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (studio.WorktreeReceipt, error) {
	d := b.Development
	if d.Stage == flow.DevelopmentImplement {
		return a.openImplementationWorkspace(ctx, q, b, m)
	}
	if err := a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{OperationKeys: []string{d.GitRepository}}); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	var base string
	if d.Stage == flow.DevelopmentFix {
		if m.Node.ConflictRepair != nil {
			return a.conflictDevelopmentWorkspace(ctx, q, b, m)
		}
		assignment, err := a.root.flow.ReadFixAssignment(ctx, q)
		if err != nil {
			return studio.WorktreeReceipt{}, err
		}
		workspace, err := a.developmentContinuationWorkspace(ctx, q, b, m, assignment)
		if err != nil {
			return studio.WorktreeReceipt{}, err
		}
		if workspace.Path != "" {
			return workspace, nil
		}
		var ref studio.ImplementationReference
		if err := developmentInput(m, "implementation", &ref); err != nil {
			return studio.WorktreeReceipt{}, err
		}
		previous, err := studio.ReadImplementation(ctx, d.GitRepository, ref)
		if err != nil {
			return studio.WorktreeReceipt{}, err
		}
		base = previous.Commit
	}
	return studio.AllocateWorktree(ctx, studio.WorktreeCommand{Origin: developmentOrigin(q), GitRepository: d.GitRepository, Root: d.WorktreeRoot, BaseCommit: base}, a.developmentLease(q, developmentOrigin(q)))
}

func (a *agentRuntime) developmentContinuationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial, assignment flow.FixAssignment) (studio.WorktreeReceipt, error) {
	d := b.Development
	if b.FixPreviousLane == nil {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	var implementation studio.AgentRunID
	if assignment.Mode == "original_implementer_resume" {
		implementation = studio.AgentRunID(assignment.Lineage.PreviousRun)
	}
	workspace, err := a.store.ResolveFixWorkspace(ctx, request, *b.FixPreviousLane, implementation, d.Workspace)
	if err != nil || workspace == nil {
		return studio.WorktreeReceipt{}, err
	}
	if workspace.GitRepository != d.GitRepository {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	if err = a.developmentLease(q, workspace.Origin).Validate(ctx, workspace.Origin, workspace.Path); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	return *workspace, nil
}

func (a *agentRuntime) admitDevelopmentReviewer(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (studio.RunManifest, error) {
	if b.AdmissionError != nil {
		return studio.RunManifest{}, b.AdmissionError
	}
	b, err := a.prepareWorkCrew(ctx, q, b)
	if err != nil {
		return studio.RunManifest{}, err
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if err := a.bindTokenBudget(ctx, q, &b, request); err != nil {
		return studio.RunManifest{}, err
	}
	var prepared PreparationArtifact
	var gate flow.ReviewGateEvidence
	if err := developmentInput(material, "preparation", &prepared); err != nil {
		return studio.RunManifest{}, err
	}
	if err := developmentInput(material, "gate", &gate); err != nil {
		return studio.RunManifest{}, err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil || flow.ReviewCandidateReference(*prepared.Candidate) != gate.Binding.Candidate {
		return studio.RunManifest{}, studio.ErrConflict
	}
	snapshot, err := a.assignedCrew(ctx, q, b.Crew)
	if err != nil {
		return studio.RunManifest{}, err
	}
	raw, err := json.Marshal(snapshot.Material())
	if err != nil {
		return studio.RunManifest{}, err
	}
	crew, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		return studio.RunManifest{}, err
	}
	var specification string
	if err = developmentInput(material, "specification", &specification); err != nil {
		return studio.RunManifest{}, err
	}
	m, err := a.store.AdmitReviewer(ctx, studio.ReviewerCommand{Request: request, Crew: crew, Budget: claimBudget(q.ExecutionPolicy, b.Budget), Repository: b.Development.GitRepository, Candidate: *prepared.Candidate, Gate: studio.StructuralGateReference(gate.Binding.Gate), Specification: material.TaskObjective, Acceptance: specification, SourcePaths: b.Development.SourcePaths, Scratch: b.Execution.Scratch})
	if err != nil {
		return m, err
	}
	return m, validateDevelopmentReviewPacket(ctx, b.Development.GitRepository, material, m.Admission.Review, gate.Binding)
}

func validateDevelopmentReviewPacket(ctx context.Context, repository string, material flow.ClaimMaterial, p *studio.ReviewerPacket, binding flow.ReviewBinding) error {
	actual := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(p.Candidate), Gate: flow.ReviewGateReference(p.Gate), Head: p.Head, Commit: p.Commit, Tree: p.Tree}
	var implementation studio.ImplementationReference
	if err := developmentInput(material, "implementation", &implementation); err != nil {
		return err
	}
	candidate, err := studio.ReadCandidate(ctx, repository, p.Candidate)
	if err != nil {
		return err
	}
	if actual != binding || candidate.Implementation != implementation {
		return studio.ErrConflict
	}
	return nil
}

// Findings strings contain JSON ReviewFinding records; they never select the
// candidate binding or authorize triage. Flow validates the complete verdict.
func developmentVerdict(output *studio.LoopOutput, binding flow.ReviewBinding) (flow.ReviewVerdict, error) {
	v := flow.ReviewVerdict{Binding: binding, Findings: []flow.ReviewFinding{}}
	if output == nil || output.Contract != "findings_and_verdict" {
		return v, studio.ErrConflict
	}
	switch output.Verdict {
	case "pass":
		if len(output.Findings) != 0 {
			return v, studio.ErrConflict
		}
		v.Verdict = flow.DevelopmentReviewPassed
	case "fail":
		if len(output.Findings) == 0 {
			return v, studio.ErrConflict
		}
		v.Verdict = flow.DevelopmentChangesRequested
		for _, raw := range output.Findings {
			finding, err := flow.DecodeReviewFinding([]byte(raw))
			if err != nil {
				return v, err
			}
			v.Findings = append(v.Findings, finding)
		}
	default:
		return v, studio.ErrConflict
	}
	return v, nil
}

func (a *agentRuntime) developmentModelScope(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (studio.RunManifest, studio.WorktreeReceipt, *studio.ToolEffectAuthority, error) {
	stage := b.Development.Stage
	var m studio.RunManifest
	var workspace studio.WorktreeReceipt
	var err error
	var processAuthority *studio.ToolEffectAuthority
	if q.ResumeExisting {
		m, workspace, processAuthority, err = a.resumedModelScope(ctx, q, b)
		if err == nil {
			return m, workspace, a.bindToolEffectAuthority(q, b, processAuthority), nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return m, workspace, nil, err
		}
	}
	if stage == flow.DevelopmentReview {
		m, err = a.admitDevelopmentReviewer(ctx, q, b, material)
	} else {
		workspace, err = a.developmentWorkspace(ctx, q, b, material)
		if err == nil {
			b.Execution.Workspace = workspace.Path
			if material.Node.ConflictRepair != nil {
				b.RepairWorkspace = &workspace
			}
			m, processAuthority, err = a.admitCodingWorkspace(ctx, q, b, workspace)
		}
	}
	if err != nil {
		return m, workspace, processAuthority, err
	}
	return m, workspace, a.bindToolEffectAuthority(q, b, processAuthority), nil
}

func (a *agentRuntime) bindToolEffectAuthority(q flow.ExecutionRequest, b AgentBinding, authority *studio.ToolEffectAuthority) *studio.ToolEffectAuthority {
	if b.Development.Stage == flow.DevelopmentReview {
		return authority
	}
	if authority == nil {
		authority = &studio.ToolEffectAuthority{}
	}
	repository := b.Development.GitRepository
	authority.WorkspaceWriteReady = func(ctx context.Context) error {
		return a.root.flow.ValidateExecutionOperationAvailable(ctx, q, repository)
	}
	authority.WithWorkspaceWrite = func(ctx context.Context, id string, execute func() (bool, error)) error {
		return a.withDevelopmentEffect(ctx, q, repository, "file-"+id, execute)
	}
	if authority.Current != nil {
		authority.WithEffect = func(ctx context.Context, id string, execute func() (bool, error)) error {
			return a.withDevelopmentEffect(ctx, q, repository, "process-"+id, execute)
		}
	}
	return authority
}

func (a *agentRuntime) captureDevelopmentFix(ctx context.Context, m studio.RunManifest, w studio.WorktreeReceipt, commit string, lease studio.WorktreeLeasePort) (studio.ImplementationReference, error) {
	var node flow.Node
	if m.Admission.Origin.NodeRun == nil || m.Admission.Origin.NodeRun.Material == nil || json.Unmarshal(m.Admission.Origin.NodeRun.Material.Node, &node) != nil {
		return studio.ImplementationReference{}, studio.ErrConflict
	}
	if node.ConflictRepair != nil {
		return a.store.CaptureAdmittedConflictImplementation(ctx, m, w, commit, lease)
	}
	return a.store.CaptureFixImplementation(ctx, m, w, commit, lease)
}

// Same-Run claim transfer changes execution authority, not the allocation's
// immutable ownership. Capture keeps the original provenance under the live lease.
func captureModelImplementation(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, w studio.WorktreeReceipt, commit string, lease studio.WorktreeLeasePort) (flow.ArtifactOutput, error) {
	if q.ResumeExisting {
		origin := m.Admission.Origin.NodeRun
		if origin == nil || origin.RunID != q.RunID {
			return flow.ArtifactOutput{}, studio.ErrConflict
		}
		q.Epoch, q.ClaimToken = origin.Epoch, origin.ClaimToken
	}
	return CaptureImplementationArtifact(ctx, q, studio.ImplementationCommand{Worktree: w, Commit: commit}, lease)
}
