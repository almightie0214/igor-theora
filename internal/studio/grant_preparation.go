package studio

import (
	"context"
	"database/sql"
)

// refreshWinner proves a direct committed rotation, not merely a changed revision.
func (s *Store) refreshWinner(ctx context.Context, old, current AccountSnapshot) (AccountSnapshot, error) {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var winner string
		if e := tx.QueryRowContext(ctx, `SELECT winner FROM studio_refresh_claims WHERE credential=? AND account=? AND generation=? AND principal=? AND state='committed'`, old.CredentialRevision, old.ID, old.AuthGeneration, old.PrincipalRef).Scan(&winner); e != nil {
			return ErrConflict
		}
		if winner != current.CredentialRevision {
			return ErrConflict
		}
		var uncertain int
		if e := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_refresh_claims WHERE credential=? AND state='refresh_unknown'`, winner).Scan(&uncertain); e != nil {
			return e
		}
		if uncertain != 0 {
			return ErrRefreshUnknown
		}
		return nil
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	return current, nil
}

type refreshFlight struct {
	done    chan struct{}
	account AccountSnapshot
	err     error
}

// prepareGrant shares one owner result; waiter cancellation does not cancel the
// owner. The owner's bounded exchange is synchronous, never a detached worker.
func (s *Store) prepareGrant(ctx context.Context, a AccountSnapshot, exchange func(context.Context, []byte) (verifiedGrant, error)) (AccountSnapshot, error) {
	s.refreshMu.Lock()
	if f := s.refreshes[a.ID]; f != nil {
		s.refreshMu.Unlock()
		select {
		case <-ctx.Done():
			return AccountSnapshot{}, ctx.Err()
		case <-f.done:
			if f.err != nil {
				return AccountSnapshot{}, f.err
			}
			if f.account.AuthGeneration != a.AuthGeneration || f.account.PrincipalRef != a.PrincipalRef {
				return AccountSnapshot{}, ErrConflict
			}
			return f.account, nil
		}
	}
	f := &refreshFlight{done: make(chan struct{})}
	if s.refreshes == nil {
		s.refreshes = make(map[AccountID]*refreshFlight)
	}
	s.refreshes[a.ID] = f
	s.refreshMu.Unlock()
	f.account, f.err = s.refreshGrant(ctx, a, exchange)
	s.refreshMu.Lock()
	delete(s.refreshes, a.ID)
	close(f.done)
	s.refreshMu.Unlock()
	return f.account, f.err
}

func (s *Store) refreshGrant(ctx context.Context, a AccountSnapshot, exchange func(context.Context, []byte) (verifiedGrant, error)) (AccountSnapshot, error) {
	// A completed concurrent winner can be reused only inside the same authority.
	current, err := s.Account(ctx, a.ID)
	if err != nil {
		return AccountSnapshot{}, err
	}
	if current.AuthGeneration != a.AuthGeneration || current.PrincipalRef != a.PrincipalRef || current.Spec.Auth != AuthReady {
		return AccountSnapshot{}, ErrConflict
	}
	if current.CredentialRevision != a.CredentialRevision {
		return s.refreshWinner(ctx, a, current)
	}
	claim, err := s.claimRefresh(ctx, a)
	if err != nil {
		return AccountSnapshot{}, err
	}
	var protected []byte
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		latest, e := accountAt(ctx, tx, a.ID)
		if e != nil {
			return e
		}
		if !sameGrant(latest, claim) {
			return ErrConflict
		}
		return tx.QueryRowContext(ctx, `SELECT protected FROM studio_credentials WHERE account=? AND revision=?`, a.ID, a.CredentialRevision).Scan(&protected)
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	defer clear(protected)
	plain, err := unprotectCredential(protected)
	if err != nil {
		return AccountSnapshot{}, ErrRefreshUnknown
	}
	defer clear(plain)
	grant, err := exchange(ctx, plain)
	if err != nil {
		return AccountSnapshot{}, ErrRefreshUnknown
	}
	return s.commitRefresh(ctx, claim, grant)
}
