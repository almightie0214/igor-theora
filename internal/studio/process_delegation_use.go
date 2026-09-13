package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type DelegatedProcessBinding struct {
	Goal, Task, Kind, Run, Workspace, Scratch string
	CrewDigest                                [32]byte
}

type DelegatedProcessRequest struct {
	Gate                                        *StructuralGateCommand
	Project, Command, PolicyRevision, Kind, Run string
	Scope                                       ProcessDelegationScope
	Execution                                   ExecutionScope
	Crew                                        CrewMaterial
}

// AuthorizeDelegatedProcess consumes an existing operator grant. Current must
// authenticate the Flow claim and its reserved concrete paths; it runs outside
// Studio's writer lock. Dispatch must repeat the current claim/authority check.
func (s *Store) AuthorizeDelegatedProcess(ctx context.Context, c DelegatedProcessRequest, current func(context.Context) error) (out ProcessApproval, err error) {
	if current == nil || !validKey(c.Command) || !validKey(c.Run) {
		return out, ErrProcessAuthority
	}
	if err = delegatedCrew(c); err != nil {
		return out, err
	}
	if err = current(ctx); err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		d, e := delegationHead(ctx, tx, c.Project, c.Scope.Goal, c.Scope.Task)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrDelegationUnavailable
		}
		if e != nil {
			return e
		}
		if e = activeDelegation(ctx, tx, d, c.PolicyRevision); e != nil {
			return errors.Join(ErrDelegationUnavailable, e)
		}
		if e = validateDelegationUse(d, c); e != nil {
			return errors.Join(ErrDelegationUnavailable, e)
		}
		out, e = retainDelegatedApproval(ctx, tx, d, c)
		return e
	})
	return
}

func delegatedCrew(c DelegatedProcessRequest) error {
	if c.Crew.project != c.Project || c.Crew.digest == [32]byte{} {
		return ErrProcessAuthority
	}
	var m struct {
		Role  struct{ ID string }
		Tools []string
	}
	if json.Unmarshal([]byte(c.Crew.content), &m) != nil {
		return ErrConflict
	}
	if c.Kind == "gate" && (m.Role.ID == "implementer" || m.Role.ID == "fixer") {
		return nil
	}
	if c.Kind == "process" && m.Role.ID != "reviewer" && slices.Contains(m.Tools, "process.run") {
		return nil
	}
	return ErrProcessAuthority
}

func validateDelegationUse(d ProcessDelegation, c DelegatedProcessRequest) error {
	p, e := d.Payload, c.Execution
	if p.Project != c.Project || p.ScopeDigest != ProcessDelegationScopeDigest(c.Scope) || !slices.Contains(p.Scope.Kinds, c.Kind) {
		return ErrProcessAuthority
	}
	if p.Profile != e.Profile || p.ProfileRevision != e.Revision || p.Platform != e.Platform || e.ScopeDigest == [32]byte{} {
		return ErrProcessAuthority
	}
	if err := delegatedCommand(c); err != nil {
		return err
	}
	for _, pair := range [][2]string{{p.Scope.WorktreeRoot, e.Workspace}, {p.Scope.ScratchRoot, e.Scratch}} {
		actual, err := physicalDirectory(pair[1])
		if err != nil || actual != pair[1] || !delegatedPath(pair[0], pair[1]) {
			return ErrProcessAuthority
		}
	}
	return nil
}

func delegatedCommand(c DelegatedProcessRequest) error {
	if c.Kind != "gate" {
		if c.Gate != nil {
			return ErrProcessAuthority
		}
		return nil
	}
	if c.Gate == nil || c.Gate.Execution != c.Execution || c.Execution.ScopeDigest != StructuralGateScopeDigest(*c.Gate) {
		return ErrProcessAuthority
	}
	return delegatedGateScope(c.Scope, *c.Gate)
}

func delegatedPath(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func retainDelegatedApproval(ctx context.Context, tx *sql.Tx, d ProcessDelegation, c DelegatedProcessRequest) (out ProcessApproval, err error) {
	p := d.Payload.ApprovalCommand
	p.DelegationID = d.ID
	p.Command = d.ID + "/" + c.Command
	p.ScopeDigest = c.Execution.ScopeDigest
	p.Binding = DelegatedProcessBinding{Goal: c.Scope.Goal, Task: c.Scope.Task, Kind: c.Kind, Run: c.Run, Workspace: c.Execution.Workspace, Scratch: c.Execution.Scratch, CrewDigest: c.Crew.digest}
	p.ApprovedAt = time.Now().UTC()
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_approvals WHERE project=? AND command=?`, c.Project, p.Command).Scan(&out.ID, &raw)
	if err == nil {
		if err = json.Unmarshal(raw, &out.Payload); err != nil {
			return out, err
		}
		p.ApprovedAt = out.Payload.ApprovedAt
		wanted, _ := json.Marshal(p)
		if string(wanted) != string(raw) {
			return ProcessApproval{}, ErrConflict
		}
		out.Digest = sha256.Sum256(raw)
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.ID, err = newID("approval-")
	if err != nil {
		return out, err
	}
	raw, err = json.Marshal(p)
	if err != nil {
		return out, err
	}
	out.Payload, out.Digest = p, sha256.Sum256(raw)
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_process_approvals VALUES(?,?,?,?)`, out.ID, c.Project, p.Command, raw)
	return
}

func validateApprovalDelegation(ctx context.Context, tx *sql.Tx, c ApprovalCommand) error {
	var d ProcessDelegation
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT id,payload FROM studio_process_delegations WHERE project=? AND id=?`, c.Project, c.DelegationID).Scan(&d.ID, &raw); err != nil {
		return err
	}
	if json.Unmarshal(raw, &d.Payload) != nil {
		return ErrConflict
	}
	if c.Binding.Goal != d.Payload.Scope.Goal || c.Binding.Task != d.Payload.Scope.Task || !slices.Contains(d.Payload.Scope.Kinds, c.Binding.Kind) {
		return ErrProcessAuthority
	}
	if c.Approver != d.Payload.Approver || c.ExpiresAt.After(d.Payload.ExpiresAt) {
		return ErrProcessAuthority
	}
	return activeDelegation(ctx, tx, d, c.PolicyRevision)
}
