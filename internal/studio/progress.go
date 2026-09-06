package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode"
)

const progressSchemaSQL = `CREATE TABLE IF NOT EXISTS studio_progress(run_id TEXT NOT NULL REFERENCES studio_loops(run_id), step INTEGER NOT NULL, checkpoint BLOB NOT NULL, PRIMARY KEY(run_id,step));`

// ProgressPolicy is trusted request/Role policy, frozen in the loop request.
// WindowSteps is an observation interval, not a total step budget.
type ProgressPolicy struct {
	Revision    string
	WindowSteps uint64
}

type ProgressCheckpoint struct {
	Step              uint64
	Invocations       uint64
	ToolCalls         uint64
	Generation        uint64
	LeaseThroughStep  uint64
	NoProgressWindows uint64
	Action            string
	Signal            string
	Report            string
	Invocation        string
	Call              string
	ContextView       string
}

type progressTracker struct {
	policy         ProgressPolicy
	checkpoint     ProgressCheckpoint
	seen           map[[32]byte]bool
	windowProgress bool
}

func newProgressTracker(p ProgressPolicy, view string) *progressTracker {
	return &progressTracker{policy: p, checkpoint: ProgressCheckpoint{Generation: 1, LeaseThroughStep: p.WindowSteps, ContextView: view}, seen: make(map[[32]byte]bool)}
}

// Only successful broker evidence counts. Identity churn, different file names,
// range slicing and whitespace do not by themselves prove new information.
// A truncated byte prefix cannot prove normalized novelty: leading whitespace
// can move its cutoff while the normalized full source remains unchanged.
func (p *progressTracker) observe(tool *LoopTool, result ToolResult) {
	if result.Status != ToolSucceeded || result.Truncated || tool.Name == "source.read" {
		return
	}
	text := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(result.Output))
	if text == "" {
		return
	}
	key := sha256.Sum256([]byte(text))
	if !p.seen[key] {
		p.seen[key] = true
		p.windowProgress = true
		p.checkpoint.Signal = "new_normalized_tool_material"
	}
}

func (p *progressTracker) advance(r *LoopResult, invocation string) ProgressCheckpoint {
	c := &p.checkpoint
	c.Step++
	c.Invocations = uint64(len(r.Dispatches))
	c.ToolCalls = uint64(len(r.Calls))
	c.Invocation = invocation
	c.Call = ""
	if len(r.Calls) > 0 {
		c.Call = r.Calls[len(r.Calls)-1]
	}
	c.Action = "observe"
	if c.Step%p.policy.WindowSteps == 0 {
		if p.windowProgress {
			c.Generation++
			c.NoProgressWindows = 0
			c.Action = "renew"
		} else {
			c.NoProgressWindows++
			c.Action = progressAction(c.NoProgressWindows)
		}
		if c.Action != "suspend" {
			c.LeaseThroughStep = c.Step + p.policy.WindowSteps
		}
		p.windowProgress = false
	}
	return *c
}

func (e *AgentExecutor) checkpointLoop(ctx context.Context, command LoopCommand, invocation string, p *progressTracker, r *LoopResult, input *ChatInput) error {
	c := p.advance(r, invocation)
	if err := e.store.saveProgress(ctx, command.Lane, command.Run, c); err != nil {
		return err
	}
	r.Progress = c
	switch c.Action {
	case "request_checkpoint":
		input.Messages = append(input.Messages, ChatMessage{Role: "system", Content: `No mechanical progress observed. Include a structured progress object in your next action: {"state":"current state","facts":["verified facts"],"next_action":"specific correction"}. This self-report does not renew the lease.`})
	case "correct":
		input.Messages = append(input.Messages, ChatMessage{Role: "system", Content: "No mechanical progress after checkpoint request. Correct the repeated action or submit a valid terminal result; another unchanged observation window suspends this Run."})
	}
	return nil
}

func progressAction(windows uint64) string {
	switch windows {
	case 1:
		return "request_checkpoint"
	case 2:
		return "correct"
	default:
		return "suspend"
	}
}

func (s *Store) saveProgress(ctx context.Context, lane LaneRef, run AgentRunID, c ProgressCheckpoint) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO studio_progress(run_id,step,checkpoint) VALUES(?,?,?)`, run, c.Step, raw)
		return err
	})
}

// ProgressCheckpoint reads one exact durable observation, not permission to
// replay a Run or release an unknown effect. The loop fence remains authoritative.
func (s *Store) ProgressCheckpoint(ctx context.Context, lane LaneRef, run AgentRunID, step uint64) (c ProgressCheckpoint, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND step=?`, run, step).Scan(&raw); err != nil {
			return err
		}
		return json.Unmarshal(raw, &c)
	})
	return
}
