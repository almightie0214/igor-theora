package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

const tokenSupervisionSchema = `
CREATE TABLE IF NOT EXISTS studio_token_checks (event TEXT PRIMARY KEY, run_id TEXT NOT NULL, request BLOB NOT NULL, exceeded INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS studio_token_assessments (event TEXT PRIMARY KEY, account TEXT NOT NULL, run_id TEXT NOT NULL, invocation TEXT UNIQUE NOT NULL, request BLOB NOT NULL, crew BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS studio_token_requests (invocation TEXT PRIMARY KEY, request BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS studio_token_results (event TEXT PRIMARY KEY, assessment BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS studio_token_continuations (run_id TEXT NOT NULL, invocation TEXT NOT NULL, event TEXT NOT NULL, receipt BLOB NOT NULL, PRIMARY KEY(run_id,invocation));
CREATE TABLE IF NOT EXISTS studio_token_corrections (invocation TEXT PRIMARY KEY, event TEXT NOT NULL REFERENCES studio_token_assessments(event), previous TEXT UNIQUE NOT NULL, feedback TEXT NOT NULL);
CREATE VIEW IF NOT EXISTS studio_token_invocations AS SELECT event,account,run_id,invocation,request,crew FROM studio_token_assessments UNION ALL SELECT a.event,a.account,a.run_id,c.invocation,a.request,a.crew FROM studio_token_corrections c JOIN studio_token_assessments a ON a.event=c.event;
CREATE TRIGGER IF NOT EXISTS studio_token_corrections_no_update BEFORE UPDATE ON studio_token_corrections BEGIN SELECT RAISE(ABORT,'immutable token correction'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_corrections_no_delete BEFORE DELETE ON studio_token_corrections BEGIN SELECT RAISE(ABORT,'immutable token correction'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_continuations_no_update BEFORE UPDATE ON studio_token_continuations BEGIN SELECT RAISE(ABORT,'immutable submission continuation'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_continuations_no_delete BEFORE DELETE ON studio_token_continuations BEGIN SELECT RAISE(ABORT,'immutable submission continuation'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_checks_no_update BEFORE UPDATE ON studio_token_checks BEGIN SELECT RAISE(ABORT,'immutable token check'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_checks_no_delete BEFORE DELETE ON studio_token_checks BEGIN SELECT RAISE(ABORT,'immutable token check'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_assessments_no_update BEFORE UPDATE ON studio_token_assessments BEGIN SELECT RAISE(ABORT,'immutable token assessment'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_assessments_no_delete BEFORE DELETE ON studio_token_assessments BEGIN SELECT RAISE(ABORT,'immutable token assessment'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_requests_no_update BEFORE UPDATE ON studio_token_requests BEGIN SELECT RAISE(ABORT,'immutable supervisor request'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_requests_no_delete BEFORE DELETE ON studio_token_requests BEGIN SELECT RAISE(ABORT,'immutable supervisor request'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_results_no_update BEFORE UPDATE ON studio_token_results BEGIN SELECT RAISE(ABORT,'immutable supervisor result'); END;
CREATE TRIGGER IF NOT EXISTS studio_token_results_no_delete BEFORE DELETE ON studio_token_results BEGIN SELECT RAISE(ABORT,'immutable supervisor result'); END;
`

func (s *Store) recordTokenCheck(ctx context.Context, c LoopCommand, request budgetplan.Request, exceeded bool) error {
	// Normal checkpoints retain counters and immutable references, not another
	// copy of all historical consumption and work material.
	request.Observation.Samples, request.Observation.Evidence = nil, nil
	raw, _ := json.Marshal(request)
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO studio_token_checks VALUES(?,?,?,?) ON CONFLICT(event) DO NOTHING`, request.ID, c.Run, raw, exceeded)
		return err
	})
}

func (s *Store) prepareTokenAssessment(ctx context.Context, c LoopCommand, request budgetplan.Request) (out budgetplan.Request, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT request FROM studio_token_assessments WHERE event=?`, request.ID).Scan(&raw)
		if err == nil {
			return json.Unmarshal(raw, &out)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		admission, err := sessionAdmissionTx(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		runs, err := admittedWorkRuns(ctx, tx, admission)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT a.run_id,r.assessment FROM studio_token_results r JOIN studio_token_assessments a ON a.event=r.event WHERE a.account=? ORDER BY a.rowid`, request.Observation.Account)
		if err != nil {
			return err
		}
		for rows.Next() {
			var source AgentRunID
			var a budgetplan.Assessment
			if err := rows.Scan(&source, &raw); err != nil {
				rows.Close()
				return err
			}
			if !runs[source] {
				continue
			}
			if err := json.Unmarshal(raw, &a); err != nil {
				rows.Close()
				return err
			}
			request.History = append(request.History, a)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		raw, _ = json.Marshal(request)
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_token_assessments VALUES(?,?,?,?,?,?)`, request.ID, request.Observation.Account, c.Run, "supervisor-"+request.ID, raw, admission.Budget.Supervisor)
		out = request
		return err
	})
	return
}

func (s *Store) supervisorCrew(ctx context.Context, run AgentRunID, invocation string) (raw []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT crew FROM studio_token_invocations WHERE invocation=? AND run_id=?`, invocation, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) && strings.HasPrefix(invocation, "selection-attempt-") {
		var logical string
		aliasErr := s.db.QueryRowContext(ctx, `SELECT invocation FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND json_extract(receipt,'$.Binding.Invocation')=?`, run, invocation).Scan(&logical)
		if aliasErr == nil {
			err = s.db.QueryRowContext(ctx, `SELECT crew FROM studio_token_invocations WHERE invocation=? AND run_id=?`, logical, run).Scan(&raw)
		} else if !errors.Is(aliasErr, sql.ErrNoRows) {
			return nil, aliasErr
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return
}

func validateTokenRequest(ctx context.Context, tx *sql.Tx, c CodexDispatchCommand) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT p.request FROM studio_token_requests p JOIN studio_selections s ON json_extract(s.owner,'$.Studio.AgentRun')=? AND json_extract(s.receipt,'$.Binding.Invocation')=? JOIN studio_token_invocations a ON a.invocation=s.invocation AND a.run_id=json_extract(s.owner,'$.Studio.AgentRun') WHERE p.invocation=?`, c.Run, c.Request.ID, c.Request.ID).Scan(&raw); err != nil {
		return err
	}
	expected, _ := json.Marshal(c.Request)
	if string(raw) != string(expected) {
		return ErrConflict
	}
	return nil
}
