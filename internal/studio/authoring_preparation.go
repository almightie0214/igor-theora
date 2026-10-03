package studio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type AuthoringPrepare struct {
	Project   string
	Case      string
	Revision  uint64
	Digest    [32]byte
	Principal string
	Target    string
	Authority string
	Compiler  string
	Template  string
}

// The complete command is compiled before approval and never reconstructed at
// publish time. Decision is reserved first, avoiding a command/digest cycle.
type AuthoringPreparation struct {
	Request         AuthoringPrepare
	RegistrationKey string
	Decision        string
	Command         json.RawMessage
	CommandDigest   [32]byte
}

// AuthoringCompiler is a trusted pure adapter to the existing Flow compiler.
// It must not perform IO while the authoring writer transaction is held.
type AuthoringCompiler func(AuthoringRevision, string, string) (json.RawMessage, error)

func (s *Store) PrepareAuthoring(ctx context.Context, request AuthoringPrepare, compile AuthoringCompiler) (out AuthoringPreparation, err error) {
	if compile == nil || !validKey(request.Target) || !validKey(request.Authority) || !validKey(request.Compiler) || !validKey(request.Template) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		revision, err := queryAuthoringDraft(ctx, tx, request.Project, request.Case, request.Revision)
		if err != nil {
			return err
		}
		if revision.Revision != request.Revision || revision.Digest != request.Digest || revision.Principal != request.Principal {
			return ErrConflict
		}
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_authoring_preparations WHERE project=? AND case_id=? AND revision=? AND target=? AND authority=? AND compiler=? AND template=?`, request.Project, request.Case, request.Revision, request.Target, request.Authority, request.Compiler, request.Template).Scan(&raw)
		if err == nil {
			return json.Unmarshal(raw, &out)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		decision, err := newID("authoring-decision-")
		if err != nil {
			return err
		}
		out = AuthoringPreparation{Request: request, RegistrationKey: hex.EncodeToString(key[:]), Decision: decision}
		out.Command, err = compile(revision, out.RegistrationKey, decision)
		if err != nil {
			return err
		}
		if len(out.Command) == 0 || !json.Valid(out.Command) {
			return ErrConflict
		}
		out.CommandDigest = sha256.Sum256(out.Command)
		raw, err = json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_authoring_preparations VALUES(?,?,?,?,?,?,?,?,?)`, request.Project, request.Case, request.Revision, request.Target, request.Authority, request.Compiler, request.Template, decision, raw)
		return err
	})
	if err != nil {
		return AuthoringPreparation{}, err
	}
	return out, nil
}

type AuthoringApproval struct {
	Project       string
	Case          string
	Principal     string
	Decision      string
	CommandDigest [32]byte
}

func queryAuthoringPreparation(ctx context.Context, tx *sql.Tx, project, id, principal, decision string) (out AuthoringPreparation, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT snapshot FROM studio_authoring_preparations WHERE project=? AND case_id=? AND decision=?`, project, id, decision).Scan(&raw)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Request.Principal != principal {
		return AuthoringPreparation{}, ErrConflict
	}
	return out, nil
}

// ApproveAuthoring records exact human approval only. It cannot publish or start
// anything. A lost response reuses this Decision, including after later edits.
func (s *Store) ApproveAuthoring(ctx context.Context, approval AuthoringApproval) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		preparation, err := queryAuthoringPreparation(ctx, tx, approval.Project, approval.Case, approval.Principal, approval.Decision)
		if err != nil {
			return err
		}
		if preparation.CommandDigest != approval.CommandDigest {
			return ErrConflict
		}
		var principal string
		var digest []byte
		err = tx.QueryRowContext(ctx, `SELECT principal,command_digest FROM studio_authoring_decisions WHERE decision=?`, approval.Decision).Scan(&principal, &digest)
		if err == nil {
			if principal != approval.Principal || len(digest) != 32 || [32]byte(digest) != approval.CommandDigest {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_authoring_decisions VALUES(?,?,?)`, approval.Decision, approval.Principal, approval.CommandDigest[:])
		return err
	})
}

func (s *Store) QueryAuthoringPreparation(ctx context.Context, project, id, principal, decision string) (out AuthoringPreparation, approved bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = queryAuthoringPreparation(ctx, tx, project, id, principal, decision)
		if err != nil {
			return err
		}
		var count int
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_authoring_decisions WHERE decision=? AND principal=? AND command_digest=?`, decision, principal, out.CommandDigest[:]).Scan(&count)
		approved = count == 1
		return err
	})
	if err != nil {
		return AuthoringPreparation{}, false, err
	}
	return out, approved, nil
}
