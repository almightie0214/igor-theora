package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// These handles resolve existing owner evidence. They neither publish new
// evidence nor authorize a process or arbitrary access to another Run.
func (s *Store) reviewerEvidenceSource(ctx context.Context, m RunManifest, c ToolCall) ([]byte, error) {
	if c.OriginRun == "" || c.OriginRun == m.ID {
		switch c.Source {
		case "gate:stdout", "gate:stderr":
			g, err := ReadStructuralGate(m.Admission.Review.Gate)
			if err != nil {
				return nil, err
			}
			data := g.Check.Stdout
			if c.Source == "gate:stderr" {
				data = g.Check.Stderr
			}
			return reviewerEvidenceRange(data, c)
		case "implementation:processes":
			origin, err := s.reviewerImplementationRun(ctx, m)
			if err != nil {
				return nil, err
			}
			data, err := s.reviewerProcessIndex(ctx, origin)
			if err != nil {
				return nil, err
			}
			return reviewerEvidenceRange(data, c)
		default:
			return s.reopenToolSource(ctx, m, m.ID, c.Source, c.Offset, c.Limit)
		}
	}
	origin, err := s.reviewerImplementationRun(ctx, m)
	if err != nil || c.OriginRun != origin {
		return nil, permissionDeniedError(errors.New("bound implementation Run required"))
	}
	var data []byte
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		evidence, err := loadStoredToolEvidence(ctx, tx, origin, c.Source)
		if err != nil {
			return err
		}
		if evidence.kind != "process" || !settledToolStatus(evidence.result.Status) {
			return permissionDeniedError(errors.New("settled implementation process receipt required"))
		}
		data = evidence.body // processToolResult excludes environment and approval.
		return nil
	})
	if err != nil {
		return nil, err
	}
	return reviewerEvidenceRange(data, c)
}

func (s *Store) reviewerImplementationRun(ctx context.Context, m RunManifest) (AgentRunID, error) {
	i := m.Admission.Review.Implementation
	p := i.Provenance
	if p.Project != m.Admission.Lane.Room.Project {
		return "", ErrConflict
	}
	submission, _, _, found, err := s.readImplementationSubmissionResult(ctx, string(p.SourceAgentRun), true)
	if err != nil {
		return "", err
	}
	if !found || submission.Project != p.Project || submission.Goal != p.Goal || submission.Task != p.Task || submission.WorkExecution != p.RunID || submission.ProspectiveTree != i.Tree {
		return "", permissionDeniedError(errors.New("exact implementation submission required"))
	}
	return p.SourceAgentRun, nil
}

// Only locator metadata is selected. Output stays in the existing process
// receipts, and no invocation request, environment or private chat is copied.
func (s *Store) reviewerProcessIndex(ctx context.Context, origin AgentRunID) ([]byte, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT call_id,receipt FROM studio_process_calls WHERE run_id=? ORDER BY call_id`, origin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type entry struct {
		Call, Invocation string
		Status           ToolStatus
	}
	entries := []entry{}
	for rows.Next() {
		var call string
		var raw []byte
		if err := rows.Scan(&call, &raw); err != nil {
			return nil, err
		}
		var r processReceipt
		if err := json.Unmarshal(raw, &r); err != nil || r.Run != origin || r.Call != call || !validStoredToolStatus(r.Status) {
			return nil, ErrConflict
		}
		entries = append(entries, entry{call, r.Invocation, r.Status})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		OriginRun  AgentRunID
		TestedTree string
		Processes  []entry
	}{origin, "not recorded; implementation association is not final-tree verification", entries})
}

func reviewerEvidenceRange(data []byte, c ToolCall) ([]byte, error) {
	if invalidToolRange(c) || c.Offset > len(data) {
		return nil, ErrConflict
	}
	return slices.Clone(data[c.Offset : c.Offset+min(c.Limit, len(data)-c.Offset)]), nil
}
