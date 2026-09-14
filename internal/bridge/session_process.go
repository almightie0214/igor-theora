package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"runtime"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) admitCodingWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, w studio.WorktreeReceipt) (studio.RunManifest, *studio.ProcessToolAuthority, error) {
	b, err := a.prepareWorkCrew(ctx, q, b)
	if err != nil {
		return studio.RunManifest{}, nil, err
	}
	var authority *studio.ProcessToolAuthority
	if b.ProcessTools {
		if b.BindProcess == nil {
			return studio.RunManifest{}, nil, studio.ErrProcessAuthority
		}
		var err error
		b.Execution, authority, err = b.BindProcess(ctx, w, b.Execution, b.Crew)
		if err != nil {
			return studio.RunManifest{}, nil, err
		}
	} else {
		material, err := json.Marshal(struct {
			Origin             studio.WorktreeOrigin
			Workspace, Scratch string
		}{w.Origin, w.Path, b.Execution.Scratch})
		if err != nil {
			return studio.RunManifest{}, nil, err
		}
		b.Execution.ScopeDigest = sha256.Sum256(material)
	}
	m, err := a.admit(ctx, q, b)
	return m, authority, err
}

type sessionProcess struct {
	Run                             string
	Goal                            flow.GoalID
	Task                            flow.TaskID
	Execution                       studio.ExecutionScope
	Profile                         studio.ProcessProfile
	ApprovalID                      string
	ApprovalCommand                 string
	DelegationID, DelegationCommand string
	finished                        bool
}

// Coding and Gate derive separate exact receipts from the same Task grant.
// A new Run binds a new receipt; resuming the same manifest retains its receipt.
func (s *developmentSession) bindProcess(ctx context.Context, q flow.ExecutionRequest, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ProcessToolAuthority, error) {
	if q.ResumeExisting && scope.ApprovalID != "" {
		return scope, s.processAuthority(q, w, scope), nil
	}
	p, err := prepareSessionProcess(q, w, scope)
	if err != nil {
		return scope, nil, err
	}
	scope = p.Execution
	s.mu.Lock()
	if s.processes == nil {
		s.processes = map[string]*sessionProcess{}
	}
	s.processes[q.RunID] = p
	s.mu.Unlock()
	defer func() { s.mu.Lock(); p.finished = true; s.mu.Unlock() }()
	for {
		changed := s.signal.observe()
		approved, delegation, err := s.delegatedApproval(ctx, q, req, "process", scope, nil)
		if err != nil && !delegationPending(err) {
			return scope, nil, err
		}
		s.mu.Lock()
		if err == nil {
			p.ApprovalID, p.ApprovalCommand = approved.ID, approved.Payload.Command
			p.DelegationID, p.DelegationCommand = delegation.ID, delegation.Payload.Command
		}
		id := p.ApprovalID
		s.mu.Unlock()
		if id != "" {
			scope.ApprovalID = id
			return scope, s.processAuthority(q, w, scope), nil
		}
		select {
		case <-ctx.Done():
			return scope, nil, ctx.Err()
		case <-changed:
		}
	}
}

func prepareSessionProcess(q flow.ExecutionRequest, w studio.WorktreeReceipt, scope studio.ExecutionScope) (*sessionProcess, error) {
	scope.Profile, scope.Platform = "trusted-local-"+runtime.GOOS, runtime.GOOS+"/"+runtime.GOARCH
	scope.ApprovalID, scope.ScopeDigest = "", [32]byte{}
	raw, err := json.Marshal(struct {
		Run       string
		Worktree  studio.WorktreeReceipt
		Execution studio.ExecutionScope
	}{q.RunID, w, scope})
	if err != nil {
		return nil, err
	}
	scope.ScopeDigest = sha256.Sum256(raw)
	p := &sessionProcess{Run: q.RunID, Goal: q.Goal, Task: q.Task, Execution: scope}
	for _, profile := range studio.ProcessProfiles() {
		if profile.ID == scope.Profile && profile.Platform == scope.Platform {
			p.Profile = profile
		}
	}
	if p.Profile.ID == "" {
		return nil, studio.ErrProcessProfileStale
	}
	return p, nil
}

func (s *developmentSession) processAuthority(q flow.ExecutionRequest, w studio.WorktreeReceipt, scope studio.ExecutionScope) *studio.ProcessToolAuthority {
	return &studio.ProcessToolAuthority{Worktree: &w, Current: func(ctx context.Context, p studio.ProcessApproval) error {
		if p.ID != scope.ApprovalID || p.Payload.PolicyRevision != s.config.API.AuthorityRevision || p.Payload.Approver != s.config.API.Principal {
			return studio.ErrProcessAuthority
		}
		return s.validateProcessResources(ctx, q, w.GitRepository, "process", scope)
	}}
}

func (h *LocalAPI) sessionProcessRoutes(s *developmentSession) {
	h.routes["/api/development/processes"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []sessionProcess{}
		for _, p := range s.processes {
			if !p.finished {
				out = append(out, *p)
			}
		}
		return out, nil
	})}
}
