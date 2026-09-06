package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type AccountID string
type AuthState string

const (
	AuthRequired AuthState = "required"
	AuthReady    AuthState = "ready"
	AuthRevoked  AuthState = "revoked"
)

// AccountSpec is global, never project-scoped. QuotaGroup is the canonical
// provider evidence-backed resource key; key aliases must use the same group.
// Concurrency is an operational cap, not a claim about remote RPM/TPM or spend.
type AccountSpec struct {
	Provider     string
	Name         string
	QuotaGroup   string
	Active       bool
	Auth         AuthState
	Models       []string
	Capabilities []Capability
	Priority     int
	Concurrency  uint32
}
type AccountSnapshot struct {
	ID                    AccountID
	Revision              uint64
	Spec                  AccountSpec
	CredentialRevision    string
	AuthGeneration        uint64 `json:",omitempty"`
	ConfigurationRevision uint64 `json:",omitempty"`
	PrincipalRef          string `json:",omitempty"`
}

// AccountCommand is restricted to authenticated server administrators by composition.
// Provider and quota identity cannot change, even when an account is disabled.
type AccountCommand struct {
	Command          string
	ID               AccountID
	ExpectedRevision uint64
	Spec             AccountSpec
}

func validateAccount(c AccountCommand) error {
	if !validKey(c.Command) || !validKey(c.Spec.Name) || !validKey(c.Spec.QuotaGroup) || len(c.Spec.Models) == 0 || len(c.Spec.Models) > 100 || len(c.Spec.Capabilities) > 10 {
		return errors.New("invalid account command")
	}
	if c.Spec.Auth != AuthRequired && c.Spec.Auth != AuthReady && c.Spec.Auth != AuthRevoked {
		return errors.New("invalid authentication state")
	}
	for _, model := range c.Spec.Models {
		if _, err := ResolveModel(c.Spec.Provider, model, c.Spec.Capabilities); err != nil {
			return err
		}
	}
	return nil
}

func accountAt(ctx context.Context, tx *sql.Tx, id AccountID) (out AccountSnapshot, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_accounts WHERE id=? ORDER BY revision DESC LIMIT 1`, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

func accountReplay(ctx context.Context, tx *sql.Tx, command string, request []byte) (out AccountSnapshot, found bool, err error) {
	var previous, raw []byte
	err = tx.QueryRowContext(ctx, `SELECT request,snapshot FROM studio_accounts WHERE command=?`, command).Scan(&previous, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if !bytes.Equal(previous, request) {
		return out, true, ErrConflict
	}
	err = json.Unmarshal(raw, &out)
	return out, true, err
}

func saveAccount(ctx context.Context, tx *sql.Tx, command string, request []byte, out AccountSnapshot) error {
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_accounts VALUES(?,?,?,?,?)`, out.ID, out.Revision, command, request, raw)
	return err
}

func (s *Store) PublishAccount(ctx context.Context, c AccountCommand) (out AccountSnapshot, err error) {
	if err = validateAccount(c); err != nil {
		return
	}
	request, _ := json.Marshal(c)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		replay, found, e := accountReplay(ctx, tx, c.Command, request)
		if e != nil {
			return e
		}
		if found {
			out = replay
			return nil
		}
		out = AccountSnapshot{Spec: c.Spec, Revision: 1}
		if c.ID == "" {
			if c.ExpectedRevision != 0 || c.Spec.Auth == AuthReady {
				return ErrConflict
			}
			id, e := newID("account-")
			if e != nil {
				return e
			}
			out.ID = AccountID(id)
		} else {
			old, e := accountAt(ctx, tx, c.ID)
			if e != nil {
				return e
			}
			if e := validateAccountUpdate(old, c); e != nil {
				return e
			}
			out.ID = c.ID
			out.Revision = old.Revision + 1
			out.CredentialRevision = old.CredentialRevision
			out.PrincipalRef = old.PrincipalRef
			out.AuthGeneration = old.AuthGeneration
			out.ConfigurationRevision = old.ConfigurationRevision
			if old.Spec.Active != c.Spec.Active || old.Spec.Auth != c.Spec.Auth {
				out.AuthGeneration++
			}
		}
		if c.Spec.Auth == AuthRevoked {
			if e := discardAccountPayloads(ctx, tx, out.ID); e != nil {
				return e
			}
		}
		out.ConfigurationRevision++
		return saveAccount(ctx, tx, c.Command, request, out)
	})
	if err != nil {
		return AccountSnapshot{}, err
	}
	return
}

func validateAccountUpdate(old AccountSnapshot, c AccountCommand) error {
	if old.Revision != c.ExpectedRevision || old.Spec.Provider != c.Spec.Provider || old.Spec.QuotaGroup != c.Spec.QuotaGroup {
		return ErrConflict
	}
	// Metadata never establishes authentication or clears a revocation.
	if old.Spec.Auth == AuthRevoked && c.Spec.Auth != AuthRevoked {
		return ErrConflict
	}
	if c.Spec.Auth == AuthReady && old.Spec.Auth != AuthReady {
		return ErrConflict
	}
	return nil
}

// Account returns metadata only. There is deliberately no hard-delete/group-move API.
func (s *Store) Account(ctx context.Context, id AccountID) (out AccountSnapshot, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error { var e error; out, e = accountAt(ctx, tx, id); return e })
	return
}
