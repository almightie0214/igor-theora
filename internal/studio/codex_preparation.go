package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// PrepareCodexGrant is the production pre-observation/pre-reservation boundary.
// force is an explicit operator refresh, never an inference replay. Unknown
// lifetime uses the reference's eight-day refresh schedule, not a guessed expiry.
func (s *Store) PrepareCodexGrant(ctx context.Context, a AccountSnapshot, force bool) (AccountSnapshot, error) {
	return s.prepareCodexGrant(ctx, a, force, codexExchange{endpoint: CodexProfile().Token, client: s.codexClient(nil)})
}

func (s *Store) prepareCodexGrant(ctx context.Context, a AccountSnapshot, force bool, wire codexExchange) (AccountSnapshot, error) {
	current, err := s.Account(ctx, a.ID)
	if err != nil {
		return AccountSnapshot{}, err
	}
	if !samePreparationAuthority(a, current) {
		return AccountSnapshot{}, ErrConflict
	}
	if current.CredentialRevision != a.CredentialRevision {
		return s.refreshWinner(ctx, a, current)
	}
	if _, err := s.BindPreparedGrant(ctx, a); errors.Is(err, ErrRefreshUnknown) {
		return s.prepareGrant(ctx, a, wire.refresh) // joins a live owner, otherwise preserves unknown
	} else if errors.Is(err, ErrConflict) {
		return s.preparationWinner(ctx, a) // winner may commit between Account and Bind
	} else if err != nil {
		return AccountSnapshot{}, err
	}
	if force {
		return s.prepareGrant(ctx, a, wire.refresh)
	}
	plain, err := s.preparationPayload(ctx, a)
	if err != nil {
		if winner, e := s.preparationWinner(ctx, a); e == nil {
			return winner, nil
		}
		return AccountSnapshot{}, err
	}
	defer clear(plain)
	var payload codexGrantPayload
	if json.Unmarshal(plain, &payload) != nil || !validCodexToken(payload.Access) {
		return AccountSnapshot{}, ErrUnavailable
	}
	now := time.Now()
	due := payload.RefreshedAt <= 0 || now.Unix()-payload.RefreshedAt >= 8*24*3600
	if payload.Expiry != nil {
		due = *payload.Expiry <= now.Add(5*time.Minute).Unix()
	}
	if !due {
		return a, nil
	}
	return s.prepareGrant(ctx, a, wire.refresh)
}

func (s *Store) preparationWinner(ctx context.Context, old AccountSnapshot) (AccountSnapshot, error) {
	current, err := s.Account(ctx, old.ID)
	if err != nil {
		return AccountSnapshot{}, err
	}
	if !samePreparationAuthority(old, current) || old.CredentialRevision == current.CredentialRevision {
		return AccountSnapshot{}, ErrConflict
	}
	return s.refreshWinner(ctx, old, current)
}

func samePreparationAuthority(a, current AccountSnapshot) bool {
	return current.Spec.Active && a.Spec.Active && current.Spec.Auth == AuthReady && current.ConfigurationRevision == a.ConfigurationRevision && current.AuthGeneration == a.AuthGeneration && current.PrincipalRef == a.PrincipalRef
}

func (s *Store) preparationPayload(ctx context.Context, a AccountSnapshot) ([]byte, error) {
	var protected []byte
	// Join the Store's short read/write serialization. An independent pooled
	// SQLite reader can otherwise race the refresh claim/commit writer.
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT protected FROM studio_credentials WHERE account=? AND revision=?`, a.ID, a.CredentialRevision).Scan(&protected)
	}); err != nil {
		return nil, ErrUnavailable
	}
	defer clear(protected)
	plain, err := unprotectCredential(protected)
	if err != nil {
		return nil, ErrUnavailable
	}
	return plain, nil
}
