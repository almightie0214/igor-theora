package crew

import (
	"context"
	"database/sql"
	"fmt"
)

// WorkCandidate contains only the immutable profile facts Flow needs for
// eligibility, deterministic comparison and assignment evidence.
type WorkCandidate struct {
	Agent  AgentID
	Role   RoleID
	Output OutputContract
	Skills string
	Tools  string
}

// WorkRegistry is a detached view of the current Crew-owned registry.
type WorkRegistry struct {
	Project    ProjectKey
	Revision   uint64
	Digest     Digest
	Candidates []WorkCandidate
}

func (r Root) QueryCurrentWorkRegistry(ctx context.Context, project ProjectKey) (WorkRegistry, error) {
	if r.store == nil {
		return WorkRegistry{}, ErrRuntimeUnavailable
	}
	return r.store.QueryCurrentWorkRegistry(ctx, project)
}

func (s *Store) QueryCurrentWorkRegistry(ctx context.Context, project ProjectKey) (out WorkRegistry, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkSchema(ctx, tx); err != nil {
			return err
		}
		var revision uint64
		if err := tx.QueryRowContext(ctx, "SELECT revision FROM crew_current_work_agents WHERE project=? LIMIT 1", project).Scan(&revision); err != nil {
			return err
		}
		current, err := queryRevision(ctx, tx, project, revision)
		if err != nil {
			return err
		}
		out.Project, out.Revision, out.Digest = current.Project, current.Revision, current.Digest
		rows, err := tx.QueryContext(ctx, `SELECT agent,role,output,skills,tools FROM crew_current_work_agents WHERE project=? AND revision=? ORDER BY agent`, project, revision)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var candidate WorkCandidate
			if err := rows.Scan(&candidate.Agent, &candidate.Role, &candidate.Output, &candidate.Skills, &candidate.Tools); err != nil {
				return err
			}
			out.Candidates = append(out.Candidates, candidate)
		}
		return rows.Err()
	})
	return out, err
}

// WorkRequest resolves an exact existing employee or selects one for new work
// within a single frozen configuration. It returns the Crew ceiling; Studio
// selects implemented Tools for the actual execution scope.
func WorkRequest(current ConfigRevision, role RoleID, assigned AgentID) (ResolveRequest, error) {
	if assigned == "" {
		a, err := SelectRoleAgent(current.Registry, role)
		if err != nil {
			return ResolveRequest{}, err
		}
		assigned = a.ID
	}
	m, err := selectSnapshotMaterial(current, assigned)
	if err != nil {
		return ResolveRequest{}, err
	}
	if m.Role.ID != role {
		return ResolveRequest{}, fmt.Errorf("Crew employee %q no longer has required Role %q", assigned, role)
	}
	p := m.Agent.Tools
	ceiling, err := ResolveEffectiveTools(role, p.ToolCatalog, p.Authority, p.Scopes)
	if err != nil {
		return ResolveRequest{}, err
	}
	return ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: assigned, Tools: ceiling.Tools()}, nil
}
