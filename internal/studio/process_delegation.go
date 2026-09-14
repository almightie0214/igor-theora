package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"time"
)

// ProcessDelegationScope is the operator-approved task and path ceiling.
// Future exact candidates may be authorized inside it; this is not a sandbox.
type ProcessDelegationScope struct {
	Repair                                                 *DelegatedRepairPolicy `json:",omitempty"`
	Goal, Task                                             string
	IntentDigest                                           [32]byte
	GitRepository, WorktreeRoot, ScratchRoot, GoExecutable string
	IntegrationGitTarget                                   IntegrationGitTarget
	Kinds                                                  []string
}

var ErrDelegationUnavailable = errors.New("no current process delegation for this task scope")

type ProcessDelegationCommand struct {
	ApprovalCommand
	Expected string
	Scope    ProcessDelegationScope
}

type ProcessDelegation struct {
	ID      string
	Digest  [32]byte
	Payload ProcessDelegationCommand
}

func ProcessDelegationScopeDigest(scope ProcessDelegationScope) [32]byte {
	raw, _ := json.Marshal(scope)
	return sha256.Sum256(raw)
}

// DelegateProcess is the sole operator-grant boundary. Runtime use of an
// existing grant takes no ProcessCaller and cannot manufacture operator status.
func (s *Store) DelegateProcess(ctx context.Context, caller ProcessCaller, c ProcessDelegationCommand) (out ProcessDelegation, err error) {
	if err = caller.validate(c.Project); err != nil {
		return out, err
	}
	if c.Approver != caller.Principal || c.PolicyRevision != caller.PolicyRevision || c.DelegationID != "" || c.Binding != (DelegatedProcessBinding{}) {
		return out, ErrProcessAuthority
	}
	c.Scope.Kinds = slices.Clone(c.Scope.Kinds)
	c.Scope.Repair = cloneDelegatedRepair(c.Scope.Repair)
	if err = validateDelegationScope(c.Scope); err != nil {
		return out, err
	}
	if c.ScopeDigest != ProcessDelegationScopeDigest(c.Scope) {
		return out, ErrConflict
	}
	if err = validateApproval(c.ApprovalCommand); err != nil {
		return out, err
	}
	c.ApprovedAt, c.ExpiresAt = c.ApprovedAt.UTC(), c.ExpiresAt.UTC()
	raw, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	out.Payload, out.Digest = c, sha256.Sum256(raw)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		old, e := delegationByCommand(ctx, tx, c.Project, c.Command)
		if e == nil {
			if old.Digest != out.Digest {
				return ErrConflict
			}
			out = old
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if c.ApprovedAt.After(time.Now()) || !c.ExpiresAt.After(time.Now()) {
			return ErrProcessAuthority
		}
		return insertDelegation(ctx, tx, &out, raw)
	})
	return
}

func validateDelegationScope(c ProcessDelegationScope) error {
	if !validKey(c.Goal) || !validKey(c.Task) || c.IntentDigest == [32]byte{} || len(c.Kinds) == 0 {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, kind := range c.Kinds {
		if (kind != "gate" && kind != "process") || seen[kind] {
			return ErrConflict
		}
		seen[kind] = true
	}
	for _, path := range []string{c.GitRepository, c.WorktreeRoot, c.ScratchRoot} {
		actual, err := physicalDirectory(path)
		if err != nil || actual != path {
			return ErrConflict
		}
	}
	if !filepath.IsAbs(c.GoExecutable) || c.IntegrationGitTarget.RepositoryRefKey == "" || c.IntegrationGitTarget.Identity == "" {
		return ErrConflict
	}
	return validateDelegatedRepair(c.Repair)
}
