package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// TemporaryToolPort connects Crew decisions to Studio admissions. It is installed
// by the trusted host. No callback, binding or ceiling comes from model JSON.
type TemporaryToolPort struct {
	Request func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error)
	Use     func(context.Context, RunManifest, string, func() error) error
}

type TemporaryToolDecision struct {
	Grant, Tool, Status, Reason string
	Evidence                    json.RawMessage
}

// TemporaryToolAdmission is an append-only new Tool admission boundary. The
// original Run manifest, Lane, workspace, context and accounting stay immutable.
type TemporaryToolAdmission struct {
	Run      AgentRunID
	Manifest [32]byte
	Decision TemporaryToolDecision
}

const temporaryToolSchema = `
CREATE TABLE IF NOT EXISTS studio_temporary_tool_admissions (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id), grant_id TEXT NOT NULL,
 admission BLOB NOT NULL, PRIMARY KEY(run_id,grant_id)
);
CREATE TRIGGER IF NOT EXISTS studio_temporary_tools_no_update BEFORE UPDATE ON studio_temporary_tool_admissions
 BEGIN SELECT RAISE(ABORT,'immutable Tool admission'); END;
CREATE TRIGGER IF NOT EXISTS studio_temporary_tools_no_delete BEFORE DELETE ON studio_temporary_tool_admissions
 BEGIN SELECT RAISE(ABORT,'retained Tool admission'); END;
`

// BindTemporaryTools is a composition-time operation, before runtime dispatch.
func (s *Store) BindTemporaryTools(port TemporaryToolPort) { s.temporaryTools = &port }

func validateTemporaryRequest(c ToolCall) error {
	if !validKey(c.RequestedTool) || strings.TrimSpace(c.Reason) == "" || strings.TrimSpace(c.Impact) == "" || len(c.Reason)+len(c.Impact) > 8192 {
		return ErrConflict
	}
	return nil
}

func (s *Store) TemporaryToolAdmissions(ctx context.Context, m RunManifest) (out []TemporaryToolAdmission, err error) {
	out = []TemporaryToolAdmission{}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT admission FROM studio_temporary_tool_admissions WHERE run_id=? ORDER BY grant_id`, m.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var a TemporaryToolAdmission
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &a); err != nil {
				return err
			}
			if a.Run != m.ID || a.Manifest != m.Digest {
				return ErrConflict
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return
}

func (s *Store) admitTemporaryTool(ctx context.Context, m RunManifest, d TemporaryToolDecision) error {
	if s.temporaryTools == nil || s.temporaryTools.Use == nil || d.Grant == "" || d.Status != "granted" {
		return ErrConflict
	}
	a := TemporaryToolAdmission{m.ID, m.Digest, d}
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return s.temporaryTools.Use(ctx, m, d.Grant, func() error {
		return s.loopTransaction(ctx, func(tx *sql.Tx) error {
			var old []byte
			err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_temporary_tool_admissions WHERE run_id=? AND grant_id=?`, m.ID, d.Grant).Scan(&old)
			if err == nil {
				// Distinct request receipts may reference the same grant. Keep the
				// first exact admission; only identity and Tool are authoritative.
				var prior TemporaryToolAdmission
				if json.Unmarshal(old, &prior) != nil || prior.Manifest != m.Digest || prior.Decision.Tool != d.Tool {
					return ErrConflict
				}
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO studio_temporary_tool_admissions VALUES(?,?,?)`, m.ID, d.Grant, raw)
			return err
		})
	})
}

func (s *Store) admittedToolNames(ctx context.Context, m RunManifest, current bool) ([]string, error) {
	var material struct {
		Tools []string
		Role  struct{ ID string }
	}
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return nil, err
	}
	if (!current || s.temporaryTools != nil) && slices.Contains([]string{"implementer", "fixer"}, material.Role.ID) {
		material.Tools = append(material.Tools, "tool.request")
	}
	admissions, err := s.TemporaryToolAdmissions(ctx, m)
	if err != nil {
		return nil, err
	}
	for _, a := range admissions {
		if current {
			if s.temporaryTools == nil || s.temporaryTools.Use == nil {
				continue
			}
			if err := s.temporaryTools.Use(ctx, m, a.Decision.Grant, func() error { return nil }); err != nil {
				continue
			}
		}
		if !slices.Contains(material.Tools, a.Decision.Tool) {
			material.Tools = append(material.Tools, a.Decision.Tool)
		}
	}
	return material.Tools, nil
}

func (s *Store) temporaryToolUse(ctx context.Context, m RunManifest, tool string, apply func() error) error {
	var material struct{ Tools []string }
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return err
	}
	if slices.Contains(material.Tools, tool) {
		return apply()
	}
	if s.temporaryTools == nil || s.temporaryTools.Use == nil {
		return errors.New("Tool denied")
	}
	admissions, err := s.TemporaryToolAdmissions(ctx, m)
	if err != nil {
		return err
	}
	for _, a := range admissions {
		if a.Decision.Tool == tool {
			return s.temporaryTools.Use(ctx, m, a.Decision.Grant, apply)
		}
	}
	return errors.New("Tool denied")
}

func (s *Store) dispatchTemporaryRequest(ctx context.Context, c ToolCall, m RunManifest) (out ToolResult, err error) {
	if s.temporaryTools == nil || s.temporaryTools.Request == nil {
		return out, ErrConflict
	}
	d, err := s.temporaryTools.Request(ctx, m, string(c.Run)+":"+c.ID, c.RequestedTool, c.Reason, c.Impact)
	if err != nil {
		return out, err
	}
	response := struct {
		Decision TemporaryToolDecision
		Applied  bool
		Error    string
	}{Decision: d}
	if d.Status == "granted" {
		if err := s.admitTemporaryTool(ctx, m, d); err != nil {
			response.Error = err.Error()
		} else {
			response.Applied = true
		}
	}
	raw, err := json.Marshal(response)
	if err != nil {
		return out, err
	}
	out = ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID, Status: ToolSucceeded, Output: raw, Digest: sha256.Sum256(raw), Size: len(raw)}
	request, _ := json.Marshal(c)
	digest := sha256.Sum256(request)
	receipt, _ := json.Marshal(out)
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := fenceToolExecutor(ctx, tx, c.Run, c.ID, false); e != nil {
			return e
		}
		var old, stored []byte
		e := tx.QueryRowContext(ctx, `SELECT request_digest,receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, c.ID).Scan(&old, &stored)
		if e == nil {
			if string(old) != string(digest[:]) {
				return ErrConflict
			}
			return json.Unmarshal(stored, &out)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, c.ID, digest[:], receipt, raw)
		return e
	})
	return
}
