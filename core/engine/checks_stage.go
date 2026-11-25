package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// The stored shape of one gate or candidate-check command.
type commandRecord struct {
	Argv            []string `json:"argv"`
	ExitCode        int      `json:"exit_code"`
	StdoutTruncated bool     `json:"stdout_truncated"`
	StderrTruncated bool     `json:"stderr_truncated"`
	OutputEvent     int      `json:"output_event"`
	Skipped         string   `json:"skipped,omitempty"`
	Label           string   `json:"label,omitempty"`
	ExpectFailure   bool     `json:"expect_failure,omitempty"`
}

type candidateChecks struct {
	ChecksKey string          `json:"checks_key"`
	Commands  []commandRecord `json:"commands,omitempty"`
	Output    string          `json:"output"`

	failureItems []gate.FailureItem // Stored at the same run-result level as gate failures.
}

type reviewEvidenceRecord struct {
	Verdict string           `json:"verdict"`
	Digest  string           `json:"asset_digest"`
	Checks  *candidateChecks `json:"candidate_checks"`
}

// A candidate may be reused only when its candidate-only checks and its review both passed on that exact
// candidate, with the current checks input and asset snapshot.
func reviewEvidence(runs []store.Run, candidate string) (*reviewEvidenceRecord, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "review" || run.Status != "succeeded" || run.CandidateCommit != candidate {
			continue
		}
		return readReviewEvidence(run)
	}
	return nil, nil
}

func readReviewEvidence(run store.Run) (*reviewEvidenceRecord, error) {
	var value reviewEvidenceRecord
	if err := json.Unmarshal(normalizeResult(run.Result), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

// A reviewer never sees these results without them passing, so the packet only needs the values themselves.
func checkSummary(checks *candidateChecks) string {
	if checks == nil {
		return ""
	}
	return checks.Output
}

func commandRecords(commands []gate.CommandResult) []commandRecord {
	records := make([]commandRecord, 0, len(commands))
	for index, command := range commands {
		records = append(records, commandRecord{Argv: command.Argv, ExitCode: command.ExitCode,
			StdoutTruncated: command.StdoutTruncated, StderrTruncated: command.StderrTruncated, OutputEvent: index + 1,
			Skipped: command.Skipped, Label: command.Label, ExpectFailure: command.ExpectFailure})
	}
	return records
}

// The review stage runs the candidate-only checks before it asks the model: the regression pairs of declared 2a
// entries first, then the Task checks. They run in the Task worktree with the gate's executor, environment
// allowlist, idle and output limits. The base definition supplies the timeout; a missing or invalid definition
// leaves the executor default in place, and the project gate owns definition validation.
func (e *Engine) runCandidateChecks(ctx context.Context, a *attemptState) (checks *candidateChecks, err error) {
	checks = &candidateChecks{}
	var report gate.Report
	// Preparation can fail before any command starts; keep its cause in the same durable summary as execution errors.
	defer func() {
		checks.Commands, checks.Output = commandRecords(report.Commands), gate.Summary(report, a.runID, "", err)
		checks.failureItems = gate.FailureItems(report)
		if ctx.Err() != nil {
			err = ctx.Err()
		} else if errors.Is(err, context.Canceled) {
			err = context.Canceled
		} else if err != nil || !report.Passed {
			err = &agent.RunError{Failure: string(graph.GateFailed), Cause: err}
		}
	}()
	if err = e.setChecking(a, true); err != nil {
		return checks, err
	}
	defer func() {
		if switchErr := e.setChecking(a, false); switchErr != nil && err == nil {
			err = switchErr
		}
	}()
	checks.ChecksKey, err = candidateChecksKey(a)
	if err != nil {
		return checks, err
	}
	opts, cleanup, err := e.checkOptions(ctx, a)
	if err != nil {
		return checks, err
	}
	defer cleanup()
	commands, basePath, err := e.gateBaseCommands(ctx, a, &opts)
	if basePath != "" {
		defer func() { err = errors.Join(err, e.removeGateBase(ctx, basePath)) }()
	}
	if err != nil {
		return checks, err
	}
	commands = append(commands, a.task.Checks...)
	if len(commands) == 0 {
		report.Passed = true
		return checks, nil
	}
	events := &gateEvents{engine: e, ctx: context.WithoutCancel(ctx), runID: a.runID}
	opts.Observe = events.observe
	report, err = e.deps.Gate.Run(ctx, a.worktree, commands, opts)
	for _, command := range report.Commands[events.delivered:] {
		events.write(command)
	}
	return checks, errors.Join(err, events.err)
}

// Candidate checks keep the base definition's timeout. Missing or invalid definitions leave the executor default;
// their validation belongs to the project gate, while a Git read failure still propagates.
func (e *Engine) checkOptions(ctx context.Context, a *attemptState) (gate.Options, func(), error) {
	opts := gate.Options{}
	definition, err := e.loadGate(ctx, a.base)
	var invalid *gateDefinitionError
	if err == nil {
		opts.Timeout = time.Duration(definition.Timeout)
	} else if !errors.Is(err, gitops.ErrFileNotFound) && !errors.As(err, &invalid) {
		return opts, nil, err
	}
	dir := e.runTemp(a.runID, "checks")
	if dir == "" {
		return opts, func() {}, nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return opts, nil, fmt.Errorf("create check run temp: %w", err)
	}
	opts.Env = make(map[string]string)
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		opts.Env[name] = dir
	}
	return opts, func() { e.removeRunTemp(dir) }, nil
}

func (e *Engine) setChecking(a *attemptState, active bool) error {
	if a.job == nil {
		return nil
	}
	e.stageMu.Lock()
	a.job.mu.Lock()
	switching := a.job.switching
	if !switching || !active {
		a.checking = active && !switching
	}
	a.job.mu.Unlock()
	e.stageMu.Unlock()
	if switching {
		return context.Canceled
	}
	if active {
		e.Wake()
	}
	return nil
}

func checksStageResult(data []byte, a *attemptState) ([]byte, error) {
	if a.stage != "review" || a.checks == nil {
		return data, nil
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	value["candidate_checks"], _ = json.Marshal(a.checks)
	if len(a.checks.failureItems) > 0 {
		value["failure_items"], _ = json.Marshal(a.checks.failureItems)
	}
	return json.Marshal(value)
}
