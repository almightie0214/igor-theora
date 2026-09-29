package studio

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
)

// WorkWorkspaceCommand contains trusted configuration and Flow's detached work
// request. Planning grants no lease and does not create directories or Git state.
type WorkWorkspaceCommand struct {
	Request       NodeRunRequest
	Execution     ExecutionScope
	GitRepository string
	WorktreeRoot  string
}

// WorkWorkspacePlan keeps allocation ownership separate from current execution
// authority. WritePaths includes the allocator slot containing receipt/commit
// records, not just its source checkout. Session is the immutable admission.
type WorkWorkspacePlan struct {
	Session    *RunManifest
	Workspace  *WorktreeReceipt
	Execution  ExecutionScope
	WritePaths []string
}

// PlanWorkWorkspace selects retained work before consulting fresh paths. Only
// replacements that never reached admission may yield a fresh plan; an explicit
// missing predecessor, corrupt admission or unsettled session fails closed.
func (s *Store) PlanWorkWorkspace(ctx context.Context, c WorkWorkspaceCommand) (WorkWorkspacePlan, error) {
	m, err := s.workspaceSession(ctx, c.Request)
	if err == sql.ErrNoRows && c.Request.ContinuationRun == "" {
		paths := workspaceWritePaths(c.Execution)
		if c.GitRepository != "" {
			paths = workspaceWritePaths(ExecutionScope{Workspace: c.WorktreeRoot, Scratch: c.Execution.Scratch})
		}
		return WorkWorkspacePlan{Execution: c.Execution, WritePaths: paths}, nil
	}
	if err != nil {
		return WorkWorkspacePlan{}, errors.Join(ErrConflict, err)
	}
	return s.PlanAdmittedWorkspace(ctx, m, c.GitRepository)
}

func (s *Store) workspaceSession(ctx context.Context, q NodeRunRequest) (RunManifest, error) {
	if q.RunID != "" {
		m, err := s.NodeRunManifest(ctx, q.Project, q.RunID)
		if !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return RunManifest{}, err
			}
			p := m.Admission.Origin.NodeRun
			if p.Goal != q.Goal || p.Task != q.Task || p.Node != q.Node || p.ExecutorKey != q.ExecutorKey {
				return RunManifest{}, ErrConflict
			}
			return m, nil
		}
	}
	if q.FreshRecovery != nil && q.ContinuationRun == "" && len(q.ReplacedRuns) == 0 {
		if err := validateFreshRecoveryRequest(&q); err != nil {
			return RunManifest{}, err
		}
		evidence, err := s.QueryWorkRecovery(ctx, *q.FreshRecovery)
		if err != nil || !evidence.FreshEligible {
			return RunManifest{}, errors.Join(ErrConflict, err)
		}
		return RunManifest{}, sql.ErrNoRows
	}
	return s.WorkSession(ctx, q)
}

// PlanAdmittedWorkspace derives the physical reservation from an already
// authenticated admission, including a same-Run claim transfer.
func (s *Store) PlanAdmittedWorkspace(ctx context.Context, m RunManifest, repository string) (WorkWorkspacePlan, error) {
	p := WorkWorkspacePlan{Session: &m, Execution: m.Admission.Execution}
	if repository == "" {
		p.WritePaths = workspaceWritePaths(p.Execution)
		return p, nil
	}
	p.WritePaths = workspaceWritePaths(ExecutionScope{Scratch: p.Execution.Scratch})
	if m.Admission.Review != nil {
		return p, nil
	}
	w, err := s.WorkSessionWorkspace(ctx, m)
	if errors.Is(err, os.ErrNotExist) {
		w, _, err = s.PreservedWorkSessionWorkspace(ctx, m)
	}
	if err != nil || w.GitRepository != repository {
		return WorkWorkspacePlan{}, errors.Join(ErrConflict, err)
	}
	p.Workspace = &w
	p.WritePaths = append(p.WritePaths, filepath.Dir(w.Path))
	return p, nil
}

func workspaceWritePaths(e ExecutionScope) []string {
	var paths []string
	if e.Scratch != "" {
		paths = append(paths, e.Scratch)
	}
	if e.Workspace != "" && e.Workspace != e.Scratch {
		paths = append(paths, e.Workspace)
	}
	return paths
}

// ValidateWorkWorkspace reopens ownership evidence immediately before use. The
// caller supplies the current Flow reservation check, never an admission token.
func (s *Store) ValidateWorkWorkspace(ctx context.Context, p WorkWorkspacePlan, authorize func(context.Context, []string) error) error {
	if authorize == nil {
		return ErrConflict
	}
	if p.Session != nil {
		m, err := s.Manifest(ctx, p.Session.Admission.Lane, p.Session.ID)
		if err != nil || m.Digest != p.Session.Digest {
			return errors.Join(ErrConflict, err)
		}
		if m.Admission.Execution != p.Execution {
			return ErrConflict
		}
	}
	if p.Workspace != nil {
		w, err := ReadWorktreeReceipt(ctx, p.Workspace.Path)
		if err != nil || w != *p.Workspace {
			return errors.Join(ErrConflict, err)
		}
	}
	return authorize(ctx, p.WritePaths)
}
