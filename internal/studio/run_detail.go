package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// RunDetail deliberately excludes admission authority, private continuation and
// invocation requests. Event pages are exact Run-scoped references, not Lane chat.
type RunDetail struct {
	TemporaryTools []TemporaryToolAdmission
	Manifest       ExecutionRun
	Executor       string

	Review *RunReviewDetail
	Events []ExecutionEvidence
	Next   int64
	More   bool
}

type RunReviewDetail struct {
	ImplementationCommit, Head, Commit, Tree string
	Candidate                                CandidateReference
	GateDigest                               [32]byte
	Report                                   RunGateReport
}

// Report bytes are UTF-8 display text rather than JSON's base64 []byte encoding.
type RunGateReport struct {
	Outcome        StructuralGateOutcome
	PolicyDigest   string
	SoftWarnings   int
	Stdout, Stderr string
	ExitCode       int
}

func (s *Store) QueryRunDetail(ctx context.Context, lane LaneRef, run AgentRunID, after int64, limit int) (out RunDetail, err error) {
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return out, err
	}
	a := m.Admission
	n := a.Origin.WorkExecution
	if n == nil {
		return out, ErrConflict
	}
	out.Manifest = ExecutionRun{ID: run, Execution: n.RunID, Goal: n.Goal, Task: n.Task, WorkUnit: n.WorkUnit, Lane: lane, ManifestDigest: m.Digest, CrewDigest: a.CrewDigest, Profile: a.Execution.Profile, ApprovalID: a.Execution.ApprovalID}
	out.TemporaryTools, err = s.TemporaryToolAdmissions(ctx, m)
	if err != nil {
		return RunDetail{}, err
	}
	out.Executor = n.ExecutorKey
	if a.Review != nil {
		p := a.Review
		gate, readErr := ReadStructuralGate(p.Gate)
		if readErr != nil {
			return RunDetail{}, readErr
		}
		out.Review = &RunReviewDetail{p.Implementation.Commit, p.Head, p.Commit, p.Tree, p.Candidate, p.Gate.Digest, RunGateReport{p.Report.Outcome, p.Report.PolicyDigest, p.Report.SoftWarnings, string(gate.Check.Stdout), string(gate.Check.Stderr), p.Report.ExitCode}}
	}
	out.Events, err = s.QueryEvidence(ctx, lane, run, after, limit)
	if err != nil {
		return RunDetail{}, err
	}
	out.Next = after
	if len(out.Events) > 0 {
		out.Next = out.Events[len(out.Events)-1].Sequence
	}
	// An exact full page may have one final empty page; never truncate history.
	out.More = len(out.Events) == limit
	return out, nil
}

type RunLogDetail struct {
	OutputContract string
	ToolResults    []RunLogToolResult
	Records        []CallRecordDetail
	Run            AgentRunID
	Dispatch       string
	Status         int
	Response       bool
	NoDispatch     bool
	StreamFailure  *CodexStreamFailure
	HTTPError      *CodexHTTPError
	Events         []InvocationEvent
	Result         *InvocationResult
}

// QueryRunLog resolves only a dispatch owned by this Run. Private request,
// protected replay material, grant/account binding and wire bytes stay internal.
func (s *Store) QueryRunLog(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) (out RunLogDetail, err error) {
	d, response, err := s.dispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return out, err
	}
	out = RunLogDetail{Run: run, Dispatch: dispatch, Status: d.Status, Response: response}
	if d.Invocation != nil {
		out.OutputContract = d.Invocation.Request.OutputContract
		out.Events = d.Invocation.Events
		out.NoDispatch = d.Invocation.NoDispatch
		if d.OAuth != nil {
			out.StreamFailure, out.HTTPError = d.OAuth.StreamFailure, d.OAuth.HTTPError
		}
		if d.Invocation.Result.Invocation != "" {
			out.Result = &d.Invocation.Result
		}
	}
	out.ToolResults, err = s.runLogToolResults(ctx, run, out.Events)
	if err != nil {
		return RunLogDetail{}, err
	}
	out.Records, err = s.queryCallRecords(ctx, lane, run, dispatch)
	return out, err
}

// Broker results are separate from provider output. Only read receipts for calls
// observed in this exact dispatch; this query never executes or settles a tool.
type RunLogToolResult struct {
	Consumption                                                           *InvocationContent `json:",omitempty"`
	Call, Status, Output, OutputEncoding, Error, Code, NextAction, Effect string
	Correctable                                                           bool `json:",omitempty"`
	Size                                                                  int
	Truncated                                                             bool
}

func (s *Store) runLogToolResults(ctx context.Context, run AgentRunID, events []InvocationEvent) ([]RunLogToolResult, error) {
	var out []RunLogToolResult
	seen := make(map[string]bool)
	for _, event := range events {
		if event.Content == nil || event.Content.Call == nil {
			continue
		}
		call := event.Content.Call
		if seen[call.ID] {
			continue
		}
		seen[call.ID] = true
		r, err := s.toolReceiptByCall(ctx, run, ToolCall{ID: call.ID, Tool: call.Name, Invocation: call.Invocation, Run: run})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if r.Run != run || r.Invocation != call.Invocation || r.Call != call.ID {
			return nil, ErrConflict
		}
		body, encoding := toolResultText(r.Output)
		item := RunLogToolResult{Call: r.Call, Status: string(r.Status), Output: body, OutputEncoding: encoding, Error: r.Error, Size: r.Size, Truncated: r.Truncated}
		consumed, err := s.consumedTool(ctx, run, call.Invocation, call.ID)
		if err == nil {
			item.Consumption = &consumed.Content
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		var processing ToolProcessingResult
		if json.Unmarshal(r.Output, &processing) == nil && processing.Stage == "preflight" && processing.Code != "" {
			item.Code, item.NextAction, item.Effect, item.Correctable = string(processing.Code), processing.NextAction, processing.Effect, processing.Correctable
		}
		out = append(out, item)
	}
	return out, nil
}

// Checkpoint pages expose observer counters and source identities, not private
// context views, guidance or arbitrary embedded continuation checkpoints.
type RunCheckpoint struct {
	Step, Invocations, ToolCalls, Generation, LeaseThroughStep, NoProgressWindows uint64
	Action, Signal, Invocation, Call                                              string
}
type RunCheckpoints struct {
	Run     AgentRunID
	Entries []RunCheckpoint
	Next    *uint64
	More    bool
}

func (s *Store) QueryRunCheckpoints(ctx context.Context, lane LaneRef, run AgentRunID, after *uint64, limit int) (out RunCheckpoints, err error) {
	if limit < 1 || limit > MaxQueryEntries {
		return out, ErrConflict
	}
	out.Run, out.Next = run, after
	out.Entries = []RunCheckpoint{}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		// nil is the first page, distinct from the cursor after durable step zero.
		rows, err := tx.QueryContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND (? IS NULL OR step>?) ORDER BY step LIMIT ?`, run, after, after, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			var c ProgressCheckpoint
			if err := json.Unmarshal(raw, &c); err != nil {
				return err
			}
			out.Entries = append(out.Entries, RunCheckpoint{c.Step, c.Invocations, c.ToolCalls, c.Generation, c.LeaseThroughStep, c.NoProgressWindows, c.Action, c.Signal, c.Invocation, c.Call})
			out.Next = &c.Step
		}
		out.More = len(out.Entries) == limit
		return rows.Err()
	})
	return out, err
}
