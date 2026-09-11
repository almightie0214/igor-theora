package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type RotationMode string

const (
	RotationContinuity RotationMode = "continuity"
	RotationSequential RotationMode = "sequential"
	RotationHeadroom   RotationMode = "headroom"
)

var ErrPolicyAuthority = errors.New("rotation policy authority required")

// PolicyCaller is supplied only by authenticated server composition, never decoded
// from a model or client payload. Principal scopes the command's durable receipt.
type PolicyCaller struct {
	Principal     string
	Administrator bool
}
type RotationCommand struct {
	Command, Provider string
	ExpectedRevision  uint64
	Mode              RotationMode
}
type RotationSnapshot struct {
	Provider string
	Revision uint64
	Mode     RotationMode
	Source   string
}

func (c PolicyCaller) validate() error {
	if !c.Administrator || !validKey(c.Principal) {
		return ErrPolicyAuthority
	}
	return nil
}
func rotationAt(ctx context.Context, tx *sql.Tx, provider string, revision uint64) (out RotationSnapshot, err error) {
	var raw []byte
	if revision == 0 {
		err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_rotation WHERE provider=? ORDER BY revision DESC LIMIT 1`, provider).Scan(&raw)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_rotation WHERE provider=? AND revision=?`, provider, revision).Scan(&raw)
	}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

// PublishRotation creates an immutable provider policy revision using CAS.
func (s *Store) PublishRotation(ctx context.Context, caller PolicyCaller, c RotationCommand) (out RotationSnapshot, err error) {
	if err = caller.validate(); err != nil {
		return
	}
	if !validKey(c.Command) || c.Provider != "openai" {
		return out, ErrConflict
	}
	if c.Mode != RotationContinuity && c.Mode != RotationSequential && c.Mode != RotationHeadroom {
		return out, ErrConflict
	}
	request, _ := json.Marshal(c)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var old, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT request,snapshot FROM studio_rotation WHERE principal=? AND command=?`, caller.Principal, c.Command).Scan(&old, &raw)
		if e == nil {
			if !bytes.Equal(old, request) {
				return ErrConflict
			}
			return json.Unmarshal(raw, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		latest, e := rotationAt(ctx, tx, c.Provider, 0)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if latest.Revision != c.ExpectedRevision {
			return ErrConflict
		}
		out = RotationSnapshot{Provider: c.Provider, Revision: latest.Revision + 1, Mode: c.Mode, Source: "user"}
		raw, _ = json.Marshal(out)
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_rotation VALUES(?,?,?,?,?,?)`, c.Provider, out.Revision, caller.Principal, c.Command, request, raw)
		return e
	})
	if err != nil {
		return RotationSnapshot{}, err
	}
	return
}

// Rotation uses revision zero for the current policy; admitted Runs use a pinned revision.
func (s *Store) Rotation(ctx context.Context, caller PolicyCaller, provider string, revision uint64) (out RotationSnapshot, err error) {
	if err = caller.validate(); err != nil {
		return
	}
	if provider != "openai" {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = rotationAt(ctx, tx, provider, revision)
		// Revision zero is an unconfigured default, not an admitted policy.
		if revision == 0 && errors.Is(e, sql.ErrNoRows) {
			out = RotationSnapshot{Provider: provider, Mode: RotationContinuity, Source: "system_default"}
			return nil
		}
		return e
	})
	return
}
