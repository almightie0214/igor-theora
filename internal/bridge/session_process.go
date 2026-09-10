package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"runtime"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) admitCodingWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, w studio.WorktreeReceipt) (studio.RunManifest, *studio.ProcessToolAuthority, error) {
	var authority *studio.ProcessToolAuthority
	if b.ProcessTools {
		if b.BindProcess == nil {
			return studio.RunManifest{}, nil, studio.ErrProcessAuthority
		}
		var err error
		b.Execution, authority, err = b.BindProcess(ctx, w, b.Execution)
		if err != nil {
			return studio.RunManifest{}, nil, err
		}
	}
	m, err := a.admit(ctx, q, b)
	return m, authority, err
}

type sessionProcess struct {
	Run        string
	Goal       flow.GoalID
	Task       flow.TaskID
	Execution  studio.ExecutionScope
	Profile    studio.ProcessProfile
	ApprovalID string
	finished   bool
}

// Coding scope approval is separate from candidate-exact Gate approval. The
// operator approves this allocated Run scope once, not each model argv.
func (s *developmentSession) bindProcess(ctx context.Context, q flow.ExecutionRequest, w studio.WorktreeReceipt, scope studio.ExecutionScope) (studio.ExecutionScope, *studio.ProcessToolAuthority, error) {
	if q.ContinuationRun != "" && scope.ApprovalID != "" {
		a := &studio.ProcessToolAuthority{Worktree: &w, Current: func(ctx context.Context, p studio.ProcessApproval) error {
			if p.ID != scope.ApprovalID || p.Payload.PolicyRevision != s.config.API.AuthorityRevision || p.Payload.Approver != s.config.API.Principal {
				return studio.ErrProcessAuthority
			}
			return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{w.Path, scope.Scratch}, EffectKeys: []string{w.Repository}})
		}}
		return scope, a, nil
	}
	scope.Profile, scope.Platform, scope.Revision = "trusted-local-"+runtime.GOOS, runtime.GOOS+"/"+runtime.GOARCH, 1
	scope.ApprovalID, scope.ScopeDigest = "", [32]byte{}
	raw, err := json.Marshal(struct {
		Run       string
		Worktree  studio.WorktreeReceipt
		Execution studio.ExecutionScope
	}{q.RunID, w, scope})
	if err != nil {
		return scope, nil, err
	}
	scope.ScopeDigest = sha256.Sum256(raw)
	p := &sessionProcess{Run: q.RunID, Goal: q.Goal, Task: q.Task, Execution: scope}
	for _, profile := range studio.ProcessProfiles() {
		if profile.ID == scope.Profile && profile.Platform == scope.Platform {
			p.Profile = profile
		}
	}
	if p.Profile.ID == "" {
		return scope, nil, studio.ErrProcessProfileStale
	}
	s.mu.Lock()
	if s.processes == nil {
		s.processes = map[string]*sessionProcess{}
	}
	s.processes[q.RunID] = p
	s.mu.Unlock()
	defer func() { s.mu.Lock(); p.finished = true; s.mu.Unlock() }()
	for {
		changed := s.signal.observe()
		s.mu.Lock()
		id := p.ApprovalID
		s.mu.Unlock()
		if id != "" {
			scope.ApprovalID = id
			authority := &studio.ProcessToolAuthority{Worktree: &w, Current: func(ctx context.Context, a studio.ProcessApproval) error {
				if a.ID != id || a.Payload.PolicyRevision != s.config.API.AuthorityRevision || a.Payload.Approver != s.config.API.Principal {
					return studio.ErrProcessAuthority
				}
				return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{w.Path, scope.Scratch}, EffectKeys: []string{w.Repository}})
			}}
			return scope, authority, nil
		}
		select {
		case <-ctx.Done():
			return scope, nil, ctx.Err()
		case <-changed:
		}
	}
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
	h.routes["/api/development/process/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c sessionApprovalCommand) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.processes[c.Run]
		if p == nil || p.finished || c.Project != s.config.API.Project {
			return nil, studio.ErrConflict
		}
		a := c.Approval
		if a.ScopeDigest != p.Execution.ScopeDigest || a.Profile != p.Profile.ID || a.Platform != p.Profile.Platform || a.ProfileRevision != p.Profile.Revision {
			return nil, studio.ErrConflict
		}
		caller := studio.ProcessCaller{Project: string(c.Project), Principal: s.config.API.Principal, PolicyRevision: s.config.API.AuthorityRevision, Operator: true}
		approval, err := s.rt.agents.store.ApproveProcess(ctx, caller, a)
		if err == nil {
			p.ApprovalID = approval.ID
		}
		return approval, err
	})}
}
