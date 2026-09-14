package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"runtime"
	"time"
)

// DevelopmentAccess records the current development policy: trusted host access
// without a separate operator prompt or expiry. Flow claims, Crew roles and
// concrete resource bindings still govern each use. Existing receipts are never
// rewritten, and an explicit revocation is not silently replaced.
func (s *Store) DevelopmentAccess(ctx context.Context, caller ProcessCaller, scope ProcessDelegationScope) (out ProcessDelegation, err error) {
	if err = caller.validate(caller.Project); err != nil {
		return out, err
	}
	if err = validateDelegationScope(scope); err != nil {
		return out, err
	}
	profile, err := processProfile("trusted-local-"+runtime.GOOS, runtime.GOOS+"/"+runtime.GOARCH)
	if err != nil {
		return out, err
	}
	digest := ProcessDelegationScopeDigest(scope)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		prior, e := delegationHead(ctx, tx, caller.Project, scope.Goal, scope.Task)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if prior.ID != "" {
			var revoked int
			if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_process_delegation_revocations WHERE project=? AND delegation=?`, caller.Project, prior.ID).Scan(&revoked); e != nil {
				return e
			}
			if revoked != 0 {
				return ErrProcessAuthority
			}
			if prior.Payload.ScopeDigest == digest && prior.Payload.Approver == caller.Principal && prior.Payload.PolicyRevision == caller.PolicyRevision {
				if e = activeDelegation(ctx, tx, prior, caller.PolicyRevision); e != nil {
					return e
				}
				out = prior
				return nil
			}
		}
		command, e := newID("development-access-")
		if e != nil {
			return e
		}
		out.Payload = ProcessDelegationCommand{Expected: prior.ID, Scope: scope, ApprovalCommand: ApprovalCommand{
			Project: caller.Project, Command: command, Approver: caller.Principal, PolicyRevision: caller.PolicyRevision,
			Profile: profile.ID, Platform: profile.Platform, RiskDigest: profile.RiskDigest, ScopeDigest: digest, ApprovedAt: time.Now().UTC(),
		}}
		raw, e := json.Marshal(out.Payload)
		if e != nil {
			return e
		}
		out.Digest = sha256.Sum256(raw)
		return insertDelegation(ctx, tx, &out, raw)
	})
	return
}
