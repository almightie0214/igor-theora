package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// These are session-local proposals, not grants. Only Studio persists approval.
// A new API session cannot approve a proposal issued by an earlier session.
type sessionPermissions struct{ previews map[string]permissionPreview }
type permissionTarget struct {
	ApprovalCommand                 string
	DelegationID, DelegationCommand string
	Kind, Run                       string
	Goal                            flow.GoalID
	Task                            flow.TaskID
	Workspace, Scratch              string
	Commands                        []string
	Profile                         studio.ProcessProfile
	ScopeDigest                     [32]byte
	ApprovalID                      string
	Finished                        bool
}
type permissionPreview struct {
	ID         string
	Target     permissionTarget
	Approval   studio.ProcessDelegationCommand
	ValidUntil time.Time
}
type permissionPreviewRequest struct {
	Project   flow.ProjectKey
	Kind, Run string
	Hours     int
}
type permissionApproveRequest struct {
	Project      flow.ProjectKey
	Preview      string
	Acknowledged bool
}

func (h *LocalAPI) sessionPermissionRoutes(s *developmentSession) {
	h.permissions = &sessionPermissions{previews: map[string]permissionPreview{}}
	h.sessionDelegationRoutes(s)
	h.routes["/api/development/permissions"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []permissionTarget{}
		for run := range s.processes {
			if p, ok := s.permissionTarget("process", run); ok {
				out = append(out, p)
			}
		}
		for run := range s.gates {
			if p, ok := s.permissionTarget("gate", run); ok {
				out = append(out, p)
			}
		}
		slices.SortFunc(out, func(a, b permissionTarget) int {
			return slices.Compare([]string{a.Kind, a.Run}, []string{b.Kind, b.Run})
		})
		return out, nil
	})}
	h.routes["/api/development/permission/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c permissionPreviewRequest) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return h.previewPermission(ctx, s, c)
	})}
	h.routes["/api/development/permission/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c permissionApproveRequest) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return h.approvePermission(ctx, s, c)
	})}
}

// Caller holds the session lock. Process permission describes the real broad
// trusted-local capability; it must not present a fictitious command allowlist.
func (s *developmentSession) permissionTarget(kind, run string) (permissionTarget, bool) {
	if kind == "gate" {
		g := s.gates[run]
		if g == nil {
			return permissionTarget{}, false
		}
		return permissionTarget{Kind: kind, Run: run, Goal: g.Goal, Task: g.Task, Workspace: g.Scope.Workspace, Scratch: g.Scope.Scratch, Commands: append([]string{g.Scope.GoExecutable}, g.Scope.Commands...), Profile: g.Profile, ScopeDigest: g.ScopeDigest, ApprovalID: g.ApprovalID, ApprovalCommand: g.ApprovalCommand, DelegationID: g.DelegationID, DelegationCommand: g.DelegationCommand, Finished: g.finished}, true
	}
	p := s.processes[run]
	if kind != "process" || p == nil {
		return permissionTarget{}, false
	}
	return permissionTarget{Kind: kind, Run: run, Goal: p.Goal, Task: p.Task, Workspace: p.Execution.Workspace, Scratch: p.Execution.Scratch, Commands: []string{"에이전트가 선택한 실행 프로그램과 인수로 코드·빌드·테스트 명령 실행 (개별 명령 허용 목록 없음)"}, Profile: p.Profile, ScopeDigest: p.Execution.ScopeDigest, ApprovalID: p.ApprovalID, ApprovalCommand: p.ApprovalCommand, DelegationID: p.DelegationID, DelegationCommand: p.DelegationCommand, Finished: p.finished}, true
}

func permissionPathsCurrent(p permissionTarget) bool {
	for _, path := range []string{p.Workspace, p.Scratch} {
		actual, err := filepath.EvalSymlinks(path)
		if err != nil || !filepath.IsAbs(path) || actual != filepath.Clean(path) {
			return false
		}
	}
	return true
}

func (h *LocalAPI) previewPermission(ctx context.Context, s *developmentSession, c permissionPreviewRequest) (permissionPreview, error) {
	p, ok := s.permissionTarget(c.Kind, c.Run)
	if !ok || p.Finished || p.ApprovalID != "" || !permissionPathsCurrent(p) {
		return permissionPreview{}, studio.ErrConflict
	}
	return h.taskDelegationPreview(ctx, s, p.Goal, p.Task, c.Hours, p)
}

func permissionIdentity(p permissionTarget) [32]byte {
	raw, _ := json.Marshal(p)
	return sha256.Sum256(raw)
}

func (h *LocalAPI) approvePermission(ctx context.Context, s *developmentSession, c permissionApproveRequest) (studio.ProcessDelegation, error) {
	v, ok := h.permissions.previews[c.Preview]
	if !ok || !c.Acknowledged {
		return studio.ProcessDelegation{}, studio.ErrConflict
	}
	caller := h.delegationCaller()
	if old, err := s.rt.agents.store.ProcessDelegationByCommand(ctx, caller, string(c.Project), v.Approval.Command); err == nil {
		return old.Delegation, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return studio.ProcessDelegation{}, err
	}
	if !v.ValidUntil.After(time.Now()) {
		return studio.ProcessDelegation{}, studio.ErrConflict
	}
	scope, err := s.taskProcessScope(ctx, flow.GoalID(v.Approval.Scope.Goal), flow.TaskID(v.Approval.Scope.Task))
	if err != nil {
		return studio.ProcessDelegation{}, err
	}
	if studio.ProcessDelegationScopeDigest(scope) != v.Approval.ScopeDigest {
		return studio.ProcessDelegation{}, studio.ErrConflict
	}
	if v.Target.Run != "" && v.Target.Kind != "task" {
		p, ok := s.permissionTarget(v.Target.Kind, v.Target.Run)
		if !ok || p.Finished || permissionIdentity(p) != permissionIdentity(v.Target) || !permissionPathsCurrent(p) {
			return studio.ProcessDelegation{}, studio.ErrConflict
		}
	}
	return s.rt.agents.store.DelegateProcess(ctx, caller, v.Approval)
}
