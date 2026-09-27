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

func insertTemporaryAdmission(ctx context.Context, tx *sql.Tx, a *TemporaryToolAdmission) error {
	if a == nil {
		return nil
	}
	var old []byte
	err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_temporary_tool_admissions WHERE run_id=? AND grant_id=?`, a.Run, a.Decision.Grant).Scan(&old)
	if err == nil {
		var prior TemporaryToolAdmission
		if json.Unmarshal(old, &prior) != nil || prior.Manifest != a.Manifest || prior.Run != a.Run || prior.Decision.Tool != a.Decision.Tool {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_temporary_tool_admissions VALUES(?,?,?)`, a.Run, a.Decision.Grant, raw)
	return err
}

func (s *Store) admittedToolNames(ctx context.Context, m RunManifest, current bool) ([]string, error) {
	var material struct {
		Tools []string
		Role  struct{ ID string }
	}
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return nil, err
	}
	if (!current || s.temporaryTools != nil) && slices.Contains([]string{"implementer", "fixer"}, material.Role.ID) && !slices.Contains(material.Tools, "tool.request") {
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
	return uniqueToolNames(material.Tools), nil
}

func uniqueToolNames(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (s *Store) composeAdmittedTools(ctx context.Context, m RunManifest, current bool) ([]InvocationToolDefinition, error) {
	names, err := s.admittedToolNames(ctx, m, current)
	if err != nil {
		return nil, err
	}
	// context.update is a Studio runtime control, not Crew Tool authority.
	names = append(names, "context.update")
	var out []InvocationToolDefinition
	byName := map[string]InvocationToolDefinition{}
	for _, definition := range nativeToolDefinitions(names) {
		if previous, ok := byName[definition.Name]; ok {
			if !sameNativeDefinition(previous, definition) {
				return nil, &toolWaitError{Reasons: []string{string(ToolCodeDefinitionConflict)}, cause: ErrConflict}
			}
			continue
		}
		byName[definition.Name] = definition
		out = append(out, definition)
	}
	return out, nil
}

func (s *Store) authorizeCurrentTemporaryUse(ctx context.Context, m RunManifest, tool string) error {
	var material struct{ Tools []string }
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return err
	}
	if slices.Contains(material.Tools, tool) || tool == "tool.request" {
		return nil
	}
	return s.temporaryToolUse(ctx, m, tool, func() error { return nil })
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
		return capabilityUnavailableError(ErrUnavailable)
	}
	admissions, err := s.TemporaryToolAdmissions(ctx, m)
	if err != nil {
		return err
	}
	denied := errors.New("Tool denied")
	for _, a := range admissions {
		if a.Decision.Tool != tool {
			continue
		}
		entered := false
		err := s.temporaryTools.Use(ctx, m, a.Decision.Grant, func() error { entered = true; return apply() })
		if entered {
			return err
		}
		if err == nil {
			return ErrConflict
		}
		denied = err
	}
	return denied
}

func (s *Store) dispatchTemporaryRequest(ctx context.Context, c ToolCall, m RunManifest) (out ToolResult, err error) {
	if s.temporaryTools == nil || s.temporaryTools.Request == nil {
		return out, capabilityUnavailableError(ErrUnavailable)
	}
	d, err := s.temporaryTools.Request(ctx, m, string(c.Run)+":"+c.ID, c.RequestedTool, c.Reason, c.Impact)
	if err != nil {
		return out, err
	}
	if d.Tool != c.RequestedTool {
		return out, ErrConflict
	}
	if d.Status == "denied" {
		return s.recordTemporaryResponse(ctx, c, d, nil, "")
	}
	if d.Status != "granted" || d.Grant == "" || s.temporaryTools.Use == nil {
		return out, ErrConflict
	}
	entered := false
	err = s.temporaryTools.Use(ctx, m, d.Grant, func() error {
		entered = true
		var e error
		out, e = s.recordTemporaryResponse(ctx, c, d, &TemporaryToolAdmission{m.ID, m.Digest, d}, "")
		return e
	})
	if entered {
		return out, err
	}
	if err == nil {
		return out, ErrConflict
	}
	return s.recordTemporaryResponse(ctx, c, d, nil, err.Error())
}

// The application and this exact command's receipt commit together. Response
// loss can replay that receipt without consulting present authority. A different
// request sharing a grant still goes through Crew.Use before writing its result.
func (s *Store) recordTemporaryResponse(ctx context.Context, c ToolCall, d TemporaryToolDecision, admission *TemporaryToolAdmission, cause string) (out ToolResult, err error) {
	type publicDecision struct {
		Tool, Status, Reason string
		Evidence             json.RawMessage `json:",omitempty"`
	}
	response := struct {
		Decision publicDecision
		Applied  bool
		Error    string
	}{Decision: publicDecision{d.Tool, d.Status, d.Reason, d.Evidence}, Applied: admission != nil, Error: cause}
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
		if e := insertTemporaryAdmission(ctx, tx, admission); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, c.ID, digest[:], receipt, raw)
		return e
	})
	return
}
