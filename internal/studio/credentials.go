package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CredentialInput owns a copy of write-only bytes. It is never serialized or logged.
// The caller must clear its original input buffer and must not populate it from a
// process environment inherited by Tool children.
type CredentialInput struct{ value []byte }

func NewCredentialInput(value []byte) *CredentialInput {
	return &CredentialInput{value: append([]byte(nil), value...)}
}
func (CredentialInput) String() string                { return "[redacted]" }
func (CredentialInput) GoString() string              { return "[redacted]" }
func (*CredentialInput) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

// ReplaceCredential writes an OS-protected immutable revision before publishing
// its reference in the same transaction. Input is consumed even on failure.
// Auth remains required until trusted provider evidence confirms authentication.
// No general-purpose credential read API or environment export is provided.
func (s *Store) ReplaceCredential(ctx context.Context, id AccountID, expected uint64, input *CredentialInput) (out AccountSnapshot, err error) {
	if input == nil {
		return out, errors.New("credential input required")
	}
	defer func() { clear(input.value); input.value = nil }()
	if len(input.value) == 0 || len(input.value) > 16384 {
		return out, errors.New("invalid credential size")
	}
	revision, err := newID("credential-")
	if err != nil {
		return out, ErrUnavailable
	}
	protected, err := protectCredential(input.value)
	if err != nil {
		return out, ErrUnavailable
	}
	defer clear(protected)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		old, e := accountAt(ctx, tx, id)
		if e != nil {
			return e
		}
		if old.Revision != expected || old.PrincipalRef != "" {
			return ErrConflict
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_credentials VALUES(?,?,?)`, revision, id, protected); e != nil {
			return ErrUnavailable
		}
		out = old
		out.Revision++
		out.AuthGeneration++
		out.CredentialRevision = revision
		out.Spec.Auth = AuthRequired
		request, _ := json.Marshal(struct {
			Account    AccountID
			Expected   uint64
			Credential string
		}{id, expected, revision})
		return saveAccount(ctx, tx, revision, request, out)
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	return
}
