package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Briefings are auxiliary observations. Original context and current effect
// authority are independently validated by their owners before further work.
func (s *Store) refreshOwnerBriefing(ctx context.Context, c *LoopCommand, m RunManifest) error {
	if c.BriefingPort == nil {
		return nil
	}
	briefing, err := c.BriefingPort(ctx)
	if err == nil {
		if _, err := ownerBriefingContext(briefing, m); err != nil {
			return err
		}
		c.Briefing = briefing
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	prior, err := s.retainedOwnerBriefing(ctx, c, m)
	if err != nil {
		return err
	}
	if m.Admission.Origin.NodeRun == nil {
		return ErrConflict
	}
	envelope := OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Observation: "owner_observation_unavailable", NodeRun: m.Admission.Origin.NodeRun.RunID, AgentRun: m.ID, Evidence: json.RawMessage(`{"status":"unavailable"}`)}
	if len(prior) != 0 {
		if err := json.Unmarshal(prior, &envelope); err != nil {
			return err
		}
		envelope.Observation = "owner_observation_stale"
	}
	c.Briefing, err = json.Marshal(envelope)
	return err
}

func (s *Store) retainedOwnerBriefing(ctx context.Context, c *LoopCommand, m RunManifest) (json.RawMessage, error) {
	if len(c.Briefing) != 0 {
		if _, err := ownerBriefingContext(c.Briefing, m); err != nil {
			return nil, err
		}
		return c.Briefing, nil
	}
	head, err := s.ContextHead(ctx, c.Lane, c.Run)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_context_heads WHERE run_id=?) OR EXISTS(SELECT 1 FROM studio_context_views WHERE run_id=?)`, c.Run, c.Run).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrConflict
		}
		return nil, nil
	}
	if err != nil || head.Invocation == nil {
		return nil, err
	}
	for i := len(head.Invocation.Content) - 1; i >= 0; i-- {
		item := head.Invocation.Content[i]
		if item.Kind != "text" || item.Role != "user" || (!strings.HasPrefix(item.ID, "protected-context-") && !strings.HasSuffix(item.ID, "-owner-briefing")) {
			continue
		}
		raw := json.RawMessage(item.Text)
		if _, err := ownerBriefingContext(raw, m); err == nil {
			return raw, nil
		}
	}
	return nil, nil
}
