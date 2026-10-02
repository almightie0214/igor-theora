package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/crew"
	"runtime"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type sessionGate struct {
	Run                             string
	Goal                            flow.GoalID
	Task                            flow.TaskID
	Candidate                       studio.CandidateReference
	Head, Commit, Tree              string
	ScopeDigest                     [32]byte
	Profile                         studio.ProcessProfile
	ApprovalID                      string
	ApprovalCommand                 string
	DelegationID, DelegationCommand string
	Scope                           sessionGateScope
	command                         studio.StructuralGateCommand
	finished                        bool
}

type sessionGateScope struct {
	Repository, Workspace, Scratch, GoExecutable string
	Commands                                     []string
}

func (s *developmentSession) bindGate(ctx context.Context, q flow.ExecutionRequest, node sessionNode) (AgentBinding, error) {
	b := node.binding
	if q.ResumeExisting {
		observed, found, err := s.rt.agents.replayGateOperation(ctx, q, b)
		if err != nil {
			return b, err
		}
		if found {
			b.Development.Gate = observed.Receipt.Command
			return b, nil
		}
	}
	// Gate needs a process principal, but never opens a model admission.
	if b.Crew.Agent == "" {
		current, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(q.Project))
		if err != nil {
			return b, err
		}
		b.Crew, err = crew.WorkRequest(current, crew.RoleImplementer, "")
		if err != nil {
			return b, err
		}
	}
	command, candidate, err := s.gateCommand(ctx, q, node)
	if err != nil {
		return b, err
	}
	g := &sessionGate{Run: q.RunID, Goal: q.Goal, Task: q.Task, Candidate: command.Candidate, Head: candidate.Head, Commit: candidate.Commit, Tree: candidate.Tree, ScopeDigest: command.Execution.ScopeDigest, command: command}
	g.Scope = sessionGateScope{Repository: command.Workspace.GitRepository, Workspace: command.Workspace.Path, Scratch: command.Execution.Scratch, GoExecutable: command.GoExecutable, Commands: []string{"go build -mod=readonly -o <fresh scratch>/structural-gate/structurecheck[.exe] ./cmd/structurecheck", "<fresh binary> -root ."}}
	for _, profile := range studio.ProcessProfiles() {
		if profile.ID == command.Execution.Profile {
			g.Profile = profile
		}
	}
	s.mu.Lock()
	s.gates[q.RunID] = g
	s.mu.Unlock()
	s.metadata.wake()
	defer func() { s.mu.Lock(); g.finished = true; s.mu.Unlock(); s.metadata.wake() }()
	approved, delegation, err := s.delegatedApproval(ctx, q, b.Crew, "gate", command.Execution, &command)
	if err != nil {
		return b, err
	}
	s.mu.Lock()
	if err == nil {
		g.ApprovalID, g.ApprovalCommand = approved.ID, approved.Payload.Command
		g.DelegationID, g.DelegationCommand = delegation.ID, delegation.Payload.Command
	}
	approval := g.ApprovalID
	s.mu.Unlock()
	if approval != "" {
		command.Execution.ApprovalID = approval
		b.Development.Gate = command
		b.Development.GateCurrent = func(ctx context.Context, p studio.ProcessApproval) error {
			if p.Payload.PolicyRevision != s.config.API.AuthorityRevision {
				return studio.ErrConflict
			}
			return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{command.Workspace.Path, command.Execution.Scratch}})
		}
		return b, nil
	}
	return b, studio.ErrProcessAuthority
}

func (s *developmentSession) gateCommand(ctx context.Context, q flow.ExecutionRequest, node sessionNode) (studio.StructuralGateCommand, studio.CandidateArtifact, error) {
	var command studio.StructuralGateCommand
	var candidate studio.CandidateArtifact
	m, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return command, candidate, err
	}
	var prepared PreparationArtifact
	if err = developmentInput(m, "preparation", &prepared); err != nil {
		return command, candidate, err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil {
		return command, candidate, flow.ErrInvalidResult
	}
	d := node.binding.Development
	candidateRef := studio.CandidateReference(*prepared.Candidate)
	candidate, err = studio.ReadCandidate(ctx, d.GitRepository, candidateRef)
	if err != nil {
		return command, candidate, err
	}
	if candidate.IntegrationGitTarget != d.IntegrationGitTarget {
		return command, candidate, studio.ErrConflict
	}
	workspace, err := studio.ReadPreparationWorkspace(ctx, d.WorktreeRoot, d.GitRepository, candidate.Preparation)
	if err != nil {
		return command, candidate, err
	}
	scratch, err := studio.AllocateScratch(ctx, node.binding.Execution.Scratch, q.RunID, func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{workspace.Path, path}})
	})
	if err != nil {
		return command, candidate, err
	}
	command = studio.StructuralGateCommand{Candidate: candidateRef, Workspace: workspace, GoExecutable: node.task.GoExecutable, Execution: studio.ExecutionScope{Workspace: workspace.Path, Scratch: scratch, Profile: "trusted-local-" + runtime.GOOS, Platform: runtime.GOOS + "/" + runtime.GOARCH}}
	command.Execution.ScopeDigest = studio.StructuralGateScopeDigest(command)
	return command, candidate, nil
}
