package studio

import (
	"context"
	"database/sql"
	"errors"
)

// BeginAuthoringRegistration chooses the one exact registration for a case.
// Another candidate returns the original preparation for receipt recovery; it
// never replaces an unknown command with a new key. Revision counters are not
// an admission condition: the user approves the stored final command itself.
func (s *Store) BeginAuthoringRegistration(ctx context.Context, approval AuthoringApproval, target, authority string) (out AuthoringPreparation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var decision string
		err := tx.QueryRowContext(ctx, `SELECT decision FROM studio_authoring_registrations WHERE project=? AND case_id=?`, approval.Project, approval.Case).Scan(&decision)
		if err == nil {
			out, err = queryAuthoringPreparation(ctx, tx, approval.Project, approval.Case, approval.Principal, decision)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		out, err = queryAuthoringPreparation(ctx, tx, approval.Project, approval.Case, approval.Principal, approval.Decision)
		if err != nil {
			return err
		}
		if out.CommandDigest != approval.CommandDigest || out.Request.Target != target || out.Request.Authority != authority {
			return ErrConflict
		}
		var approved int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_authoring_decisions WHERE decision=? AND principal=? AND command_digest=?`, approval.Decision, approval.Principal, approval.CommandDigest[:]).Scan(&approved); err != nil {
			return err
		}
		if approved != 1 {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_authoring_registrations VALUES(?,?,?)`, approval.Project, approval.Case, approval.Decision)
		return err
	})
	if err != nil {
		return AuthoringPreparation{}, err
	}
	return out, nil
}
