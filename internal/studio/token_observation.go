package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type tokenWorkEvidence struct {
	ModelRetryCharges  []modelRetryCharge
	Admission          string
	Review             json.RawMessage
	Fix                *FixAdmission
	ContextHead        string
	Submission         *LoopOutput
	ToolResults        []tokenToolEvidence
	Task               *tokenTaskEvidence
	Checkpoint         ProgressCheckpoint
	CheckpointRun      AgentRunID
	RemainingWork      string
	SubmissionContract *submissionContract      `json:",omitempty"`
	SubmissionRecovery *tokenSubmissionRecovery `json:",omitempty"`
	// Exact ordered settled invocation content includes post-checkpoint results,
	// failures and work receipts. Original payloads remain in their owner journal.
	Results []InvocationResult
}

func (s *Store) tokenObservation(ctx context.Context, c LoopCommand, r *LoopResult, detailed bool) (out budgetplan.Observation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = tokenObservationTx(ctx, tx, c, r, detailed)
		return err
	})
	return
}

func tokenObservationTx(ctx context.Context, tx *sql.Tx, c LoopCommand, r *LoopResult, detailed bool) (out budgetplan.Observation, err error) {
	if err = checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
		return
	}
	var raw, admission []byte
	err = tx.QueryRowContext(ctx, `SELECT b.summary,r.admission FROM studio_budget_accounts b JOIN studio_runs r ON r.run_id=b.head WHERE b.head=?`, c.Run).Scan(&raw, &admission)
	if err != nil {
		return
	}
	var b BudgetSummary
	var a AdmissionSnapshot
	if err = json.Unmarshal(raw, &b); err != nil {
		return
	}
	if err = json.Unmarshal(admission, &a); err != nil {
		return
	}
	out.Account, out.Run = b.Identity, string(c.Run)
	out.Submitted = r.Output != nil
	out.Used, out.Samples, err = tokenUsage(b)
	if err != nil {
		return
	}
	if a.Origin.WorkExecution != nil && a.Budget.Allocation != nil {
		out.Account, out.Used, err = workflowTokenUsage(ctx, tx, a.Origin.WorkExecution.Project, a.Origin.WorkExecution.WorkflowRun)
		if err != nil {
			return
		}
	}
	// Supervisor retries remain in the accounting journal, but do not change
	// the worker evidence or invalidate the assessment they are trying to finish.
	b.ModelRetryCharges = b.workerRetryCharges()
	work := tokenWorkEvidence{ModelRetryCharges: b.ModelRetryCharges, Admission: budgetplan.Digest(json.RawMessage(admission)), Checkpoint: b.Checkpoint, CheckpointRun: b.CheckpointRun, RemainingWork: b.RemainingWork}
	work.Submission = r.Output
	var crew struct{ Role struct{ Output string } }
	if err = json.Unmarshal(a.Crew, &crew); err != nil {
		return
	}
	work.SubmissionContract = currentSubmissionContract(crew.Role.Output)
	work.SubmissionRecovery, err = readTokenSubmissionRecovery(ctx, tx, a.Origin.WorkExecution)
	if err != nil {
		return
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT view_id FROM studio_context_heads WHERE run_id=?),'')`, c.Run).Scan(&work.ContextHead)
	if err != nil {
		return
	}
	if r.Progress.Step != 0 {
		work.Checkpoint, work.CheckpointRun = r.Progress, c.Run
	}
	out.Meter = budgetplan.Digest(struct {
		Samples      []budgetplan.Sample
		RetryCharges []modelRetryCharge
		Used         *uint64
	}{out.Samples, b.ModelRetryCharges, out.Used})
	out.Work = budgetplan.Digest(work)
	if !detailed {
		return
	}
	out.Evidence, err = tokenWorkContext(ctx, tx, a, out.Samples, &work)
	return
}

// Assemble readable detailed evidence only for an assessment. Counters and the
// immutable admission digest remain the cheap grant-time observation boundary.
func tokenWorkContext(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, samples []budgetplan.Sample, work *tokenWorkEvidence) (json.RawMessage, error) {
	material := a.Origin.WorkExecution.Material
	if a.Review != nil {
		material = reviewerWorkExecutionRequest(*a.Origin.WorkExecution, a.Review.Specification).Material
	}
	work.Task = tokenTaskContext(material)
	work.Fix = a.Fix
	if work.Task == nil {
		return nil, ErrConflict
	}
	if a.Review != nil {
		var err error
		work.Review, err = reviewerContext(a.Review)
		if err != nil {
			return nil, err
		}
	}
	var runs map[AgentRunID]bool
	if len(samples) != 0 {
		var err error
		runs, err = admittedWorkRuns(ctx, tx, a)
		if err != nil {
			return nil, err
		}
	}
	for _, sample := range samples {
		var evidence []byte
		err := tx.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch JOIN studio_selections s ON s.id=i.selection WHERE s.invocation=? AND r.kind='response' ORDER BY r.rowid DESC LIMIT 1`, sample.Invocation).Scan(&evidence)
		if err != nil {
			return nil, err
		}
		var dispatch DispatchEvidence
		if err = json.Unmarshal(evidence, &dispatch); err != nil {
			return nil, err
		}
		if !runs[AgentRunID(dispatch.Operation.Binding.AgentRun)] {
			continue
		}
		if dispatch.Invocation == nil {
			return nil, ErrConflict
		}
		retried, err := checkpointRetryRecord(ctx, tx, AgentRunID(dispatch.Operation.Binding.AgentRun), dispatch.Dispatch)
		if err != nil {
			return nil, err
		}
		if retried {
			continue
		}
		work.Results = append(work.Results, dispatch.Invocation.Result)
		if err = appendTokenToolEvidence(ctx, tx, dispatch, work); err != nil {
			return nil, err
		}
	}
	return json.Marshal(work)
}

func appendTokenToolEvidence(ctx context.Context, tx *sql.Tx, dispatch DispatchEvidence, work *tokenWorkEvidence) error {
	for _, item := range dispatch.Invocation.Result.Content {
		if item.Call == nil || item.Call.Name == "context.update" {
			continue
		}
		run := AgentRunID(dispatch.Operation.Binding.AgentRun)
		consumed, err := toolConsumptionTx(ctx, tx, run, item.Call.Invocation, item.Call.ID)
		result := consumed.Original
		var consumption *InvocationContent
		if err == nil {
			consumption = &consumed.Content
		} else if errors.Is(err, sql.ErrNoRows) {
			result, err = tokenToolReceipt(ctx, tx, run, *item.Call)
		}
		if err != nil {
			return err
		}
		if result.Status == ToolEffectUnknown && consumption == nil {
			return budgetplan.ErrUnknown
		}
		output, encoding := toolResultText(result.Output)
		work.ToolResults = append(work.ToolResults, tokenToolEvidence{Run: result.Run, Invocation: result.Invocation, Call: result.Call, Status: result.Status, Text: output, OutputEncoding: encoding, Digest: result.Digest, Size: result.Size, Truncated: result.Truncated, Error: result.Error, Consumption: consumption})
	}
	return nil
}

// Read under the observation transaction so the grant digest covers the exact
// broker receipt. Processes and file Tools have different owner journals.
func tokenToolReceipt(ctx context.Context, tx *sql.Tx, run AgentRunID, call InvocationToolCall) (ToolResult, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call.ID).Scan(&raw)
	var result ToolResult
	if err == nil {
		if err = json.Unmarshal(raw, &result); err != nil {
			return ToolResult{}, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) || call.Name != "process.run" {
		return ToolResult{}, err
	} else {
		if err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, call.ID).Scan(&raw); err != nil {
			return ToolResult{}, err
		}
		var p processReceipt
		if err := json.Unmarshal(raw, &p); err != nil {
			return result, err
		}
		result = processToolResult(p)
	}
	if result.Run != run || result.Invocation != call.Invocation || result.Call != call.ID {
		return ToolResult{}, ErrConflict
	}
	return result, nil
}

// Text is a readable projection; the exact bytes and digest remain in the
// original Tool receipt. JSON's implicit base64 encoding is not model context.
type tokenToolEvidence struct {
	Consumption      *InvocationContent `json:",omitempty"`
	Run              AgentRunID
	Invocation, Call string
	Status           ToolStatus
	Text             string
	OutputEncoding   string `json:",omitempty"`
	Digest           [32]byte
	Size             int
	Truncated        bool
	Error            string
}

// No Studio writer can change settled usage/work between the final comparison
// and the Flow grant. The read transaction is closed before calling Flow, which
// writes only its own tables. Model evaluation never holds this short fence.
func (s *Store) grantTokens(ctx context.Context, c LoopCommand, r *LoopResult, request budgetplan.Request, assessment budgetplan.Assessment) (out budgetplan.Grant, err error) {
	return c.AllocationPort.Grant(ctx, request, assessment, func(commit func() error) error {
		return s.guardTokenObservation(ctx, c, r, request, commit)
	})
}

func (s *Store) guardTokenObservation(ctx context.Context, c LoopCommand, r *LoopResult, request budgetplan.Request, commit func() error) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return ErrUnavailable
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	current, err := tokenObservationTx(ctx, tx, c, r, false)
	closeErr := tx.Rollback()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if current.Meter != request.Observation.Meter || current.Work != request.Observation.Work {
		return budgetplan.ErrStale
	}
	return commit()
}
