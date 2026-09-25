package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"
	"unicode"
)

const progressSchemaSQL = `CREATE TABLE IF NOT EXISTS studio_progress(run_id TEXT NOT NULL REFERENCES studio_loops(run_id), step INTEGER NOT NULL, checkpoint BLOB NOT NULL, PRIMARY KEY(run_id,step));`
const EvidenceProgress EvidenceKind = "progress"
const maxProgressFailureStates = 16

// ProgressPolicy is trusted request/Role policy, frozen in the loop request.
// WindowSteps is an observation interval, not a total step budget.
type ProgressPolicy struct {
	Revision    string
	WindowSteps uint64
}

type ProgressCheckpoint struct {
	Step                uint64
	Invocations         uint64
	ToolCalls           uint64
	Generation          uint64
	LeaseThroughStep    uint64
	NoProgressWindows   uint64
	Action              string
	Guidance            string
	Signal              string
	Report              string
	Invocation          string
	Call                string
	ContextView         string
	FailureTarget       string
	FailureTargetDigest [32]byte
	FailureSignature    [32]byte
	FailureSummary      string
	FailureRepeats      uint64
	FailureCorrected    bool
	FailureStates       [maxProgressFailureStates]progressFailureState
	FailureStateCount   uint8
	WindowProgress      bool
	WindowRepeated      bool
}

type progressFailureState struct {
	Target, Signature [32]byte
	Repeats           uint64
	Corrected         bool
}

type progressTracker struct {
	policy     ProgressPolicy
	checkpoint ProgressCheckpoint
	seen       map[[32]byte]bool
}

func newProgressTracker(p ProgressPolicy, view string) *progressTracker {
	return &progressTracker{policy: p, checkpoint: ProgressCheckpoint{Generation: 1, LeaseThroughStep: p.WindowSteps, ContextView: view}, seen: make(map[[32]byte]bool)}
}

type repeatedToolFailureError struct{ report string }

func (e *repeatedToolFailureError) Error() string { return e.report }

func progressActionError(c ProgressCheckpoint) error {
	if c.Action == "investigate" && c.Report != "" {
		return &repeatedToolFailureError{report: c.Report}
	}
	return nil
}

// A first failure is evidence; the same failure is repetition. For successful
// output, identity churn, different file names, range slicing and whitespace do
// not by themselves prove new information.
// A truncated byte prefix cannot prove normalized novelty: leading whitespace
// can move its cutoff while the normalized full source remains unchanged.
func (p *progressTracker) observe(tool ToolCall, result ToolResult) {
	target, label := progressToolTarget(tool)
	if result.Status == ToolFailed {
		if result.Truncated {
			p.checkpoint.WindowProgress = true
			p.checkpoint.Signal = "new_truncated_tool_failure"
			return
		}
		p.observeFailure(target, label, result)
		return
	}
	if result.Status != ToolSucceeded {
		return
	}
	p.clearFailureTarget(target)
	if result.Truncated || tool.Tool == "source.read" {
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
		p.checkpoint.WindowProgress = true
		p.checkpoint.Signal = "new_normalized_tool_material"
	}
}

func (p *progressTracker) observeFailure(target [32]byte, label string, result ToolResult) {
	detail := strings.Join(strings.Fields(result.Error+" "+string(result.Output)), " ")
	signature := sha256.Sum256(append(target[:], detail...))
	c := &p.checkpoint
	index := -1
	for i := range int(c.FailureStateCount) {
		if c.FailureStates[i].Target == target && c.FailureStates[i].Signature == signature {
			index = i
			break
		}
	}
	if index < 0 {
		// ponytail: retain the 16 most recent unresolved signatures; use an
		// owner-backed table only if one Run measurably needs a larger set.
		if c.FailureStateCount == maxProgressFailureStates {
			copy(c.FailureStates[:], c.FailureStates[1:])
			c.FailureStateCount--
		}
		c.FailureStates[c.FailureStateCount] = progressFailureState{Target: target, Signature: signature, Repeats: 1}
		c.FailureStateCount++
		c.WindowProgress = true
		c.Signal = "new_tool_failure"
		return
	}
	state := &c.FailureStates[index]
	state.Repeats++
	if c.WindowRepeated && (!state.Corrected || c.FailureCorrected) {
		return
	}
	c.FailureTarget, c.FailureTargetDigest, c.FailureSignature = label, target, signature
	c.FailureSummary, c.FailureRepeats, c.FailureCorrected = boundedStudioText(detail, 240), state.Repeats, state.Corrected
	c.WindowRepeated = true
	c.Signal = "repeated_tool_failure"
}

func (p *progressTracker) clearFailureTarget(target [32]byte) {
	c := &p.checkpoint
	var kept [maxProgressFailureStates]progressFailureState
	count := 0
	for _, state := range c.FailureStates[:c.FailureStateCount] {
		if state.Target != target {
			kept[count] = state
			count++
		}
	}
	c.FailureStates, c.FailureStateCount = kept, uint8(count)
	if c.FailureTargetDigest == target {
		c.FailureTarget, c.FailureTargetDigest = "", [32]byte{}
		c.FailureSignature, c.FailureSummary = [32]byte{}, ""
		c.FailureRepeats, c.FailureCorrected = 0, false
		c.WindowRepeated = false
	}
}

func progressToolTarget(tool ToolCall) ([32]byte, string) {
	digest := sha256.New()
	label := tool.Tool
	writeProgressPart(digest, tool.Tool)
	add := func(value string) {
		writeProgressPart(digest, value)
		if value != "" && len(label) < 160 {
			label += " " + boundedStudioText(value, 160-len(label)-1)
		}
	}
	switch tool.Tool {
	case "process.run":
		add(tool.Executable)
		for _, arg := range tool.Args {
			add(arg)
		}
	case "workspace.patch":
		for _, file := range tool.Files {
			add(file.Path)
			add(file.Operation)
		}
	case "source.read":
		add(string(tool.OriginRun))
		add(tool.Source)
		add(strconv.Itoa(tool.Offset))
		add(strconv.Itoa(tool.Limit))
	case "context.search":
		add(tool.Query)
		add(strconv.Itoa(tool.Limit))
	case "tool.request":
		add(tool.RequestedTool)
	default:
		add(tool.Path)
	}
	var out [32]byte
	copy(out[:], digest.Sum(nil))
	return out, label
}

func writeProgressPart(digest hash.Hash, value string) {
	_, _ = io.WriteString(digest, value)
	_, _ = digest.Write([]byte{0})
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
	c.Action, c.Guidance, c.Report = "observe", "", ""
	if c.WindowRepeated && c.FailureCorrected {
		c.Action = "investigate"
		c.Signal = "repeated_tool_failure"
		c.Report = fmt.Sprintf("Investigate repeated %s failure after correction: %s", c.FailureTarget, c.FailureSummary)
		c.WindowRepeated = false
	} else if c.Step%p.policy.WindowSteps == 0 {
		if c.WindowRepeated {
			c.NoProgressWindows++
			c.Signal = "repeated_tool_failure"
			c.Action = "correct"
			c.Guidance = fmt.Sprintf("Progress correction: %s produced the same failure again: %s Review that exact failure and change the diagnosis, test setup, or fix before repeating the check. Continue within the existing instructions and budget; this is not a step limit or permission to ignore unsettled effects.", c.FailureTarget, c.FailureSummary)
			c.FailureCorrected = true
			for i := range int(c.FailureStateCount) {
				if c.FailureStates[i].Signature == c.FailureSignature {
					c.FailureStates[i].Corrected = true
				}
			}
		} else if c.WindowProgress {
			c.Generation++
			c.NoProgressWindows = 0
			c.Action = "renew"
		} else {
			c.NoProgressWindows++
			c.Action = "correct"
			c.Guidance = fmt.Sprintf("Progress observation: over the last %d model/tool cycles, this observer did not detect new complete, successful Tool output (%d consecutive observation windows). This limited signal does not establish that your work has stalled. Review the latest Tool results and your remaining work. If an action adds no useful information, choose a different source, test, or hypothesis; if it is still useful, continue it. Continue executing the task within its existing instructions and budget. Do not manufacture different output merely to satisfy this observer.", p.policy.WindowSteps, c.NoProgressWindows)
		}
		// The next observation interval is not renewed execution authority.
		// Missing novelty produces guidance, never a count-based stop.
		c.LeaseThroughStep = c.Step + p.policy.WindowSteps
		c.WindowProgress = false
		c.WindowRepeated = false
	}
	return *c
}

func (s *Store) saveProgress(ctx context.Context, lane LaneRef, run AgentRunID, c ProgressCheckpoint) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(ctx, tx, run); err != nil {
			return err
		}
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO studio_progress(run_id,step,checkpoint) VALUES(?,?,?)`, run, c.Step, raw); err != nil {
			return err
		}
		if c.Action != "correct" && c.Action != "investigate" {
			return nil
		}
		reference := c.Action
		if c.Action == "correct" && c.Signal == "repeated_tool_failure" {
			reference = "failure_correction"
		}
		_, err := appendEvidenceTx(ctx, tx, EvidenceCommand{Lane: lane, Run: run, Command: fmt.Sprintf("progress-%d", c.Step), Kind: EvidenceProgress, Invocation: c.Invocation, Reference: reference, Digest: sha256.Sum256(raw)})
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
