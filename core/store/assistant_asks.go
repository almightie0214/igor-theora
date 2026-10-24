package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrAssistantAskDecided = errors.New("assistant request already decided")
	ErrAssistantAskExpired = errors.New("assistant request expired")
)

type AssistantAsk struct {
	RunID   int64          `json:"-"`
	Seq     int64          `json:"seq"`
	At      time.Time      `json:"at"`
	Kind    string         `json:"kind"`
	Path    string         `json:"path,omitempty"`
	Argv    []string       `json:"argv,omitempty"`
	Cwd     string         `json:"cwd,omitempty"`
	Outside bool           `json:"outside"`
	Tool    string         `json:"tool,omitempty"`
	Exists  bool           `json:"exists"`
	Hash    string         `json:"hash,omitempty"`
	Input   string         `json:"input,omitempty"`
	Preview string         `json:"preview,omitempty"`
	Old     string         `json:"old,omitempty"`
	New     string         `json:"new,omitempty"`
	Bytes   int            `json:"bytes"`
	Reason  string         `json:"reason"`
	Rule    *AssistantRule `json:"rule,omitempty"`
}

type AssistantRule struct {
	Kind    string   `json:"kind"`
	Target  []string `json:"target"`
	Outside bool     `json:"outside"`
	Action  string   `json:"action"`
}

const assistantActiveSQL = `SELECT EXISTS(SELECT 1 FROM runs r JOIN design_turns t ON t.run_id=r.id WHERE r.id=? AND r.stage='design' AND r.status='running' AND t.answer IS NULL AND t.error='')`
const assistantAsksSQL = `SELECT e.run_id,json_extract(e.payload,'$.assistant_ask') FROM events e WHERE e.kind='note' AND json_valid(e.payload) AND json_type(e.payload,'$.assistant_ask')='object'`

func (s *Store) AssistantRunActive(ctx context.Context, runID int64) (bool, error) {
	var active bool
	err := s.db.QueryRowContext(ctx, assistantActiveSQL, runID).Scan(&active)
	return active, err
}

func (s *Store) PendingAssistantAsks(ctx context.Context) ([]AssistantAsk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.run_id,json_extract(e.payload,'$.assistant_ask')
 FROM (SELECT id FROM runs WHERE status='running' AND stage='design') r
 CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE json_valid(e.payload) AND json_type(e.payload,'$.assistant_ask')='object'
 AND EXISTS(SELECT 1 FROM design_turns t WHERE t.run_id=r.id AND t.answer IS NULL AND t.error='')
 AND NOT EXISTS(SELECT 1 FROM events d WHERE d.run_id=e.run_id AND d.kind='note' AND json_valid(d.payload) AND json_extract(d.payload,'$.assistant_decision.seq')=json_extract(e.payload,'$.assistant_ask.seq')) ORDER BY e.seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var asks []AssistantAsk
	for rows.Next() {
		var ask AssistantAsk
		var raw string
		if err := rows.Scan(&ask.RunID, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &ask); err != nil {
			return nil, err
		}
		asks = append(asks, ask)
	}
	return asks, rows.Err()
}

const assistantDecisionSQL = `SELECT json_extract(payload,'$.assistant_decision.decision') FROM events WHERE run_id=? AND kind='note' AND json_valid(payload) AND json_extract(payload,'$.assistant_decision.seq')=? ORDER BY seq LIMIT 1`

func assistantDecision(ctx context.Context, q rowReader, runID, seq int64) (string, error) {
	var decision string
	err := q.QueryRowContext(ctx, assistantDecisionSQL, runID, seq).Scan(&decision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return decision, err
}

func (s *Store) AssistantDecision(ctx context.Context, runID, seq int64) (string, error) {
	return assistantDecision(ctx, s.db, runID, seq)
}

func assistantAskState(ctx context.Context, q rowReader, runID, seq int64) (string, error) {
	var state string
	err := q.QueryRowContext(ctx, `WITH current AS (SELECT (`+assistantDecisionSQL+`) AS decision)
 SELECT CASE WHEN decision='closed' THEN 'closed' WHEN decision IS NOT NULL THEN 'decided'
 WHEN (`+assistantActiveSQL+`) AND EXISTS(`+assistantAsksSQL+` AND e.run_id=? AND json_extract(e.payload,'$.assistant_ask.seq')=?)
 THEN 'open' ELSE 'closed' END FROM current`, runID, seq, runID, runID, seq).Scan(&state)
	return state, err
}

func (s *Store) AssistantAskState(ctx context.Context, runID, seq int64) (string, error) {
	return assistantAskState(ctx, s.db, runID, seq)
}

func (s *Store) DecideAssistantAsk(ctx context.Context, runID, seq int64, decision, by string, now time.Time) (ask AssistantAsk, err error) {
	switch by {
	case "human":
		switch decision {
		case "allow", "always", "deny":
		default:
			return ask, errors.New("invalid assistant decision")
		}
	case "engine":
		if decision != "closed" {
			return ask, errors.New("invalid assistant decision")
		}
	default:
		return ask, ErrInvalidBy
	}
	tx, err := s.beginRunRequest(ctx)
	if err != nil {
		return ask, err
	}
	defer rollback(tx, &err)
	state, err := assistantAskState(ctx, tx, runID, seq)
	if err != nil {
		return ask, err
	}
	switch state {
	case "closed":
		return ask, ErrAssistantAskExpired
	case "decided":
		return ask, ErrAssistantAskDecided
	}
	ask, err = readAssistantAsk(ctx, tx, runID, seq)
	if err != nil {
		return ask, err
	}
	if decision == "always" && ask.Rule == nil {
		return ask, errors.New("assistant request has no always rule")
	}
	if err = appendNote(ctx, tx, runID, map[string]any{"assistant_decision": map[string]any{"seq": seq, "decision": decision, "by": by}}, now); err != nil {
		return ask, err
	}
	return ask, tx.Commit()
}

func readAssistantAsk(ctx context.Context, q rowReader, runID, seq int64) (ask AssistantAsk, err error) {
	var raw string
	err = q.QueryRowContext(ctx, assistantAsksSQL+` AND e.run_id=? AND json_extract(e.payload,'$.assistant_ask.seq')=? ORDER BY e.seq LIMIT 1`, runID, seq).Scan(&ask.RunID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ask, ErrAssistantAskExpired
	}
	if err != nil {
		return ask, err
	}
	if err = json.Unmarshal([]byte(raw), &ask); err != nil {
		return ask, err
	}

	return ask, nil
}
