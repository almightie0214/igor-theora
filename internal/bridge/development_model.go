package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) developmentModel(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (flow.SettleCommand, error) {
	stage := b.Development.Stage
	contract, _ := flow.DevelopmentContract(stage)
	b.Output, b.Outcome = contract.Outputs[0], string(contract.Outcomes[0])
	m, workspace, processAuthority, err := a.developmentModelScope(ctx, q, b, material)
	if err != nil {
		return flow.SettleCommand{}, fmt.Errorf("development model scope: %w", err)
	}
	if stage != flow.DevelopmentReview {
		replay, authority, found, replayErr := a.replayOrBindDevelopmentSubmission(ctx, q, b, material, m, workspace, processAuthority)
		if replayErr != nil || found {
			return replay, replayErr
		}
		processAuthority = authority
	}
	loop, err := a.loopCommand(ctx, q, m, b.MaxOutputTokens, b.Progress, processAuthority)
	if err != nil {
		return flow.SettleCommand{}, err
	}
	result, executeErr := a.executeCodex(ctx, q, loop)
	if errors.Is(executeErr, studio.ErrRunWaiting) {
		return flow.SettleCommand{}, executeErr
	}
	c, err := normalizeAgentResult(q, m, result, b, executeErr)
	if err == nil && c.Prerequisite != nil {
		c.Prerequisite.WorkspaceDigest, err = studio.ObserveWorktreeContentIdentity(ctx, workspace)
	}
	if err != nil || c.Class != "success" {
		return c, fmt.Errorf("development model result: %w", errors.Join(err, executeErr))
	}
	if stage == flow.DevelopmentReview {
		p := m.Admission.Review
		binding := flow.ReviewBinding{Candidate: flow.ReviewCandidateReference(p.Candidate), Gate: flow.ReviewGateReference(p.Gate), Head: p.Head, Commit: p.Commit, Tree: p.Tree}
		return flow.CompleteDevelopmentReviewResult(c, q, binding, flow.DevelopmentReviewSubmission{
			Contract: result.Output.Contract, Verdict: result.Output.Verdict, Findings: result.Output.Findings,
		})
	}
	lease := a.developmentLease(q, workspace.Origin)
	var submission studio.ImplementationSubmission
	err = a.withDevelopmentEffect(ctx, q, workspace.GitRepository, "seal-submission", func() (bool, error) {
		var sealErr error
		submission, sealErr = a.store.SealImplementationSubmission(ctx, m, workspace, result, string(stage), lease)
		return sealErr == nil, sealErr
	})
	if err != nil {
		return c, fmt.Errorf("seal development submission: %w", err)
	}
	return completeDevelopmentSubmission(c, q, stage, submission, material)
}

func (a *agentRuntime) replayOrBindDevelopmentSubmission(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial, m studio.RunManifest, workspace studio.WorktreeReceipt, authority *studio.ToolEffectAuthority) (flow.SettleCommand, *studio.ToolEffectAuthority, bool, error) {
	submission, result, found, err := a.store.ReplayImplementationSubmission(ctx, m, workspace)
	if err != nil {
		return flow.SettleCommand{}, nil, false, fmt.Errorf("replay development submission: %w", err)
	}
	if found {
		c, err := normalizeAgentResult(q, m, result, b, nil)
		if err == nil {
			c, err = completeDevelopmentSubmission(c, q, b.Development.Stage, submission, material)
		}
		return c, nil, true, err
	}
	if authority == nil && b.ProcessTools {
		if b.BindProcess == nil {
			return flow.SettleCommand{}, nil, false, fmt.Errorf("development model scope: %w", studio.ErrProcessAuthority)
		}
		_, authority, err = b.BindProcess(ctx, workspace, m.Admission.Execution, b.Crew)
		if err != nil {
			return flow.SettleCommand{}, nil, false, fmt.Errorf("development model scope: %w", err)
		}
	}
	return flow.SettleCommand{}, a.bindToolEffectAuthority(q, b, authority), false, nil
}

func completeDevelopmentSubmission(c flow.SettleCommand, q flow.ExecutionRequest, stage flow.DevelopmentStage, submission studio.ImplementationSubmission, material flow.ClaimMaterial) (flow.SettleCommand, error) {
	c, err := flow.CompleteDevelopmentSubmissionResult(c, q, stage, submission)
	if err != nil {
		return c, fmt.Errorf("complete development submission: %w", err)
	}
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
	m, err := a.store.AdmitReviewer(ctx, studio.ReviewerCommand{Request: request, Crew: crew, Budget: claimBudget(q.ExecutionPolicy, b.Budget), Repository: b.Development.GitRepository, Candidate: studio.CandidateReference(*prepared.Candidate), Gate: studio.StructuralGateReference(gate.Binding.Gate), Specification: material.TaskObjective, Acceptance: specification, SourcePaths: b.Development.SourcePaths, Scratch: b.Execution.Scratch})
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

func (a *agentRuntime) developmentModelScope(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (studio.RunManifest, studio.WorktreeReceipt, *studio.ToolEffectAuthority, error) {
	stage := b.Development.Stage
	var m studio.RunManifest
	var workspace studio.WorktreeReceipt
	var err error
	var processAuthority *studio.ToolEffectAuthority
	m, workspace, processAuthority, err = a.resumedModelScope(ctx, q, b)
	if err == nil {
		return m, workspace, processAuthority, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return m, workspace, nil, err
	}
	if stage == flow.DevelopmentReview {
		m, err = a.admitDevelopmentReviewer(ctx, q, b, material)
	} else {
		workspace, err = a.developmentWorkspace(ctx, q, b, material)
		if err != nil {
			return m, workspace, processAuthority, fmt.Errorf("development workspace: %w", err)
		}
		if err == nil {
			b.Execution.Workspace = workspace.Path
			if material.Node.ConflictRepair != nil {
				b.RepairWorkspace = &workspace
			}
			m, processAuthority, err = a.admitCodingWorkspace(ctx, q, b, workspace)
			if err != nil {
				return m, workspace, processAuthority, fmt.Errorf("coding workspace admission: %w", err)
			}
		}
	}
	if err != nil {
		return m, workspace, processAuthority, err
	}
	return m, workspace, processAuthority, nil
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

func (a *agentRuntime) captureDevelopmentFix(ctx context.Context, m studio.RunManifest, w studio.WorktreeReceipt, command studio.ImplementationCommand, lease studio.WorktreeLeasePort) (studio.ImplementationReference, error) {
	var node flow.Node
	if m.Admission.Origin.NodeRun == nil || m.Admission.Origin.NodeRun.Material == nil || json.Unmarshal(m.Admission.Origin.NodeRun.Material.Node, &node) != nil {
		return studio.ImplementationReference{}, studio.ErrConflict
	}
	if node.ConflictRepair != nil {
		ref, err := a.store.CaptureAdmittedConflictImplementation(ctx, m, w, command, lease)
		if err != nil {
			err = fmt.Errorf("capture conflict fix: %w", err)
		}
		return ref, err
	}
	ref, err := a.store.CaptureFixImplementation(ctx, m, w, command, lease)
	if err != nil {
		err = fmt.Errorf("capture review fix: %w", err)
	}
	return ref, err
}
